package main

// deviceid.go — resolve the PHYSICAL device identity behind a mounted path, so a
// Volume carries the drive's real serial/model/capacity, not just an operator's
// label. Best-effort and non-fatal everywhere: a masked serial (common behind
// USB-SATA bridges and docks) or a missing tool yields an empty field, never an
// error the caller must handle. No CGO — each platform shells one native tool
// (Get-Disk on Windows via PowerShell/CIM, lsblk on Linux, diskutil on macOS)
// and parses its structured output. The platform-specific resolver lives in
// deviceid_windows.go / deviceid_unix.go behind the shared resolveDeviceIdentity.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DeviceIdentity is what we could learn about the physical device behind a path.
// Any field may be empty when the OS/bridge does not report it.
type DeviceIdentity struct {
	Serial    string `json:"serial,omitempty"`
	Model     string `json:"model,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Bus       string `json:"bus,omitempty"`  // e.g. "USB", "SATA", "NVMe" — informs the caveat note
	Note      string `json:"note,omitempty"` // caveat, e.g. serial may be the bridge's
	// Partition tells apart the partitions of one disk (see Volume.PartitionID).
	Partition string `json:"partition,omitempty"`
}

// resolved reports whether we learned anything worth recording.
func (d DeviceIdentity) resolved() bool {
	return d.Serial != "" || d.Model != "" || d.SizeBytes > 0 || d.Partition != ""
}

// deviceIdentityOf reads the device behind a path for a volume. A variable so tests
// need not probe disks.
var deviceIdentityOf = resolveDeviceIdentity

// resolveVolumeIdentity fills a volume's Serial/Model/DeviceSize/DeviceNote from
// the device behind path, best-effort. It never overwrites a good serial with a
// blank one (a later resolve from a dock that masks the serial must not erase a
// real serial captured earlier). Returns the identity it found and whether the
// volume was updated. Caller persists via Store.UpdateVolume. A volume with a
// partition recorded is never updated from another partition. One with none
// recorded takes the partition read only when all its copies are on it.
func (a *App) resolveVolumeIdentity(v *Volume, path string) (DeviceIdentity, bool) {
	id, err := deviceIdentityOf(path)
	if err != nil || !id.resolved() {
		return id, false
	}
	if same, known := partitionCompare(v.PartitionID, id.Partition); known && !same {
		return id, false
	}
	changed := false
	if id.Partition != "" && v.PartitionID == "" && a.volumeCopiesAt(v, path) {
		v.PartitionID, changed = id.Partition, true
	}
	if id.Serial != "" && id.Serial != v.Serial {
		v.Serial, changed = id.Serial, true
	}
	if id.Model != "" && id.Model != v.Model {
		v.Model, changed = id.Model, true
	}
	if id.SizeBytes > 0 && id.SizeBytes != v.DeviceSize {
		v.DeviceSize, changed = id.SizeBytes, true
	}
	if id.Note != "" && id.Note != v.DeviceNote {
		v.DeviceNote, changed = id.Note, true
	}
	if changed {
		now := time.Now().UTC()
		v.DeviceAt = &now
	}
	return id, changed
}

// volumeCopiesAt reports whether every current copy recorded on v is found
// under mount: the evidence needed before a volume recorded without a
// partition takes the partition at mount. A volume recorded before partitions
// were kept may hold copies from several partitions of its disk; binding it to
// one would leave the others' copies with a partition they are not on. A volume
// with no current copies has nothing to contradict it.
func (a *App) volumeCopiesAt(v *Volume, mount string) bool {
	root := normPath(mount)
	for _, c := range a.Store.Chunks(0) {
		for _, cp := range c.Copies {
			if cp.VolumeID != v.ID || cp.Superseded {
				continue
			}
			p := normPath(cp.Path)
			if p != root && !strings.HasPrefix(p, strings.TrimRight(root, "/")+"/") {
				return false
			}
			if _, err := os.Stat(cp.Path); err != nil {
				return false
			}
		}
	}
	return true
}

// driveTop is the topmost folder above path still on the partition of path, so that a
// folder picked anywhere on a drive stands for the whole drive. path itself when its
// partition cannot be read.
func driveTop(path string) string {
	part := strings.TrimSpace(partitionIDAt(path))
	if part == "" {
		return path
	}
	for {
		up := filepath.Dir(path)
		if up == path || !strings.EqualFold(strings.TrimSpace(partitionIDAt(up)), part) {
			return path
		}
		path = up
	}
}

// replaceQuestion asks before a drive on record is replaced, naming both.
func replaceQuestion(v *Volume, id DeviceIdentity) error {
	return refusal(
		fmt.Sprintf("%s is recorded as another drive.", v.Label),
		fmt.Sprintf("Recorded: %s. This folder is on: %s.", driveWords(v.Serial, v.PartitionID), driveWords(id.Serial, id.Partition)),
		fmt.Sprintf("Replace it only if the drive you picked is %s. Copies not found on it will show \"drive not confirmed\".", v.Label),
		fmt.Errorf("%q is recorded as %s, and this folder is on %s", v.Label, driveWords(v.Serial, v.PartitionID), driveWords(id.Serial, id.Partition)))
}

// markNotFoundOn marks every current copy on v that is not found at its recorded place
// on the drive just recorded for v. A later check of such a copy on that drive clears it.
func (a *App) markNotFoundOn(v *Volume) {
	run := &driveRun{}
	there := func(dir string) bool {
		if _, err := os.Stat(dir); err != nil {
			return false
		}
		return compareDrive(v, run.read(dir)) == driveSame
	}
	for _, c := range a.Store.Chunks(0) {
		for _, cp := range a.Store.copiesOn(c, v.ID) {
			found := true
			for _, sg := range cp.Segments {
				if sg.VolumeID == v.ID {
					found = found && there(filepath.Join(sg.Dest, c.Name))
				}
			}
			if len(cp.Segments) == 0 {
				found = there(cp.Path)
				if found && cp.CopyID != "" && !c.Mirror {
					id, state := run.copyID(c, cp.Path)
					found = state == "ok" && id == cp.CopyID
				}
			}
			if !found {
				a.Store.SetCopyDriveMark(c, v.ID, cp.Path, true)
			}
		}
	}
}

// busCaveat returns the storage-industry caveat for a bus type: USB/1394 bridges
// frequently report the bridge chip's serial (or none) rather than the drive's.
func busCaveat(bus string) string {
	switch bus {
	case "USB", "1394", "SD", "MMC":
		return "reported via a " + bus + " bridge — the serial may be the bridge/enclosure's, not the drive's"
	}
	return ""
}
