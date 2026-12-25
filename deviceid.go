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
// recorded takes the partition read only when all its copies are on it. A read that
// cannot be told from the drive on record changes nothing: only "Detect drive
// identity…" replaces a record, after asking.
func (a *App) resolveVolumeIdentity(v *Volume, path string) (DeviceIdentity, bool) {
	id, err := deviceIdentityOf(path)
	if err != nil || !id.resolved() {
		return id, false
	}
	if same, known := partitionCompare(v.PartitionID, id.Partition); known && !same {
		return id, false
	}
	if v.ID != 0 && drivesApart(v) && volumeKnown(v) {
		if d, _ := compareIdentity(v.Serial, v.PartitionID, id.Serial, id.Partition); d != driveSame {
			return id, false
		}
	}
	changed := false
	if id.Partition != "" && v.PartitionID == "" && a.volumeCopiesAt(v, path) {
		v.PartitionID, changed = id.Partition, true
	}
	if id.Serial != "" && id.Serial != v.Serial && (usableSerial(id.Serial) != "" || usableSerial(v.Serial) == "") {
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

// replaceQuestion asks before a drive on record is replaced, naming both. d says whether
// the drive read is another one or cannot be told from it.
func replaceQuestion(v *Volume, id DeviceIdentity, d driveVerdict) error {
	what := fmt.Sprintf("%s is recorded as another drive.", v.Label)
	if d == driveUnknown {
		what = fmt.Sprintf("Obelisk can't tell if this is the drive recorded for %s.", v.Label)
	}
	return refusal(
		what,
		fmt.Sprintf("Recorded: %s. This folder is on: %s.", driveWords(v.Serial, v.PartitionID), driveWords(id.Serial, id.Partition)),
		fmt.Sprintf("Replace it only if the drive you picked is %s. Mirrors, and copies not found on it, will show \"drive not confirmed\" until checked.", v.Label),
		fmt.Errorf("%q is recorded as %s, and this folder is on %s", v.Label, driveWords(v.Serial, v.PartitionID), driveWords(id.Serial, id.Partition)))
}

// replaceDrive records the drive of to on v. Every mark is saved first and the drive
// last, so a stop in between leaves too many marks and never too few, and Detect again
// finishes the job.
func (a *App) replaceDrive(v *Volume, to Volume) error {
	if err := a.Store.MarkDriveUnconfirmed(a.notFoundOn(&to)); err != nil {
		return err
	}
	return a.Store.SetVolumeIdentity(v, to)
}

// notFoundOn is every current copy on v that is not shown, by its copy ID, to be on the
// drive v names. A folder at the recorded place shows nothing, since
// drive letters are used again: a mirror, and a copy with no copy ID, are always marked.
// A full check of such a copy on that drive clears the mark.
func (a *App) notFoundOn(v *Volume) (out []driveMarkOf) {
	run := &driveRun{}
	holds := func(c *Chunk, dir, copyID string) bool {
		if _, err := os.Stat(dir); err != nil || copyID == "" || compareDrive(v, run.read(dir)) != driveSame {
			return false
		}
		id, state := run.copyID(c, dir)
		return state == "ok" && id == copyID
	}
	for _, c := range a.Store.Chunks(0) {
		for _, cp := range a.Store.copiesOn(c, v.ID) {
			found := !c.Mirror
			if len(cp.Segments) == 0 {
				found = found && holds(c, cp.Path, cp.CopyID)
			}
			for _, sg := range cp.Segments {
				if sg.VolumeID == v.ID {
					found = found && holds(c, filepath.Join(sg.Dest, c.Name), sg.CopyID)
				}
			}
			if !found {
				out = append(out, driveMarkOf{c, cp.VolumeID, cp.Path})
			}
		}
	}
	return out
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
