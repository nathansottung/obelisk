package main

// drive_match.go: a copy is recorded on the volume the person chose only when the
// folder it was written to is on that volume's drive.
//
// The drive behind a folder is read as a serial number and a partition ID (driveSerialAt
// and partitionIDAt). A volume keeps the same two. The answers:
//   - the folder's drive is another registered volume, or differs from the volume's:
//     refuse before a byte is written, and name both;
//   - a volume with no drive on record, and the folder is on the system disk or a source
//     disk: refuse, the volume isn't plugged in;
//   - the same: go on;
//   - cannot be told (the drive hides its serial, or the volume has none on record): the
//     page asks once and sends the request again with confirm_drive; the copy is then
//     stored as "drive not confirmed". It counts as a copy, but not toward offsite or a
//     second kind of media until its drive is confirmed (dimsFromCopies).
//
// Discs and tape have no serial and keep their own rules. A spanned set has no place to
// keep the mark, so it refuses a drive that cannot be told instead of asking.
//
// The drive is read once per request: the gate that runs before a job reads it and hands
// the answer to the job (rememberGateRead / driveReadFor). A direct call reads it itself.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// DriveRead is the serial and partition ID read behind a folder; "" for each one that
// could not be read.
type DriveRead struct{ Serial, Part string }

func (r DriveRead) known() bool {
	return strings.TrimSpace(r.Serial) != "" || strings.TrimSpace(r.Part) != ""
}

func readDrive(path string) DriveRead {
	return DriveRead{Serial: strings.TrimSpace(driveSerialAt(path)), Part: strings.TrimSpace(partitionIDAt(path))}
}

// driveFolder is the folder to read the drive of: the path itself, or the nearest folder
// above it that exists (a folder not made yet is on the drive of its parent).
func driveFolder(path string) string {
	if p := existingAncestor(path); p != "" {
		return p
	}
	return path
}

// The drive the gate read, kept for the job it lets start.
type gateRead struct {
	r  DriveRead
	at time.Time
}

var gateReads sync.Map // normPath of the folder -> gateRead

const gateReadFresh = 2 * time.Minute

func rememberGateRead(path string, r DriveRead) {
	gateReads.Store(normPath(path), gateRead{r, time.Now()})
}
func forgetGateRead(path string) { gateReads.Delete(normPath(path)) }

// driveReadFor is the drive of the folder, from the gate's reading when the request has
// passed one, else read now.
func driveReadFor(path string) DriveRead {
	if v, ok := gateReads.LoadAndDelete(normPath(path)); ok {
		if g := v.(gateRead); time.Since(g.at) < gateReadFresh {
			return g.r
		}
	}
	return readDrive(path)
}

type driveVerdict int

const (
	driveUnknown driveVerdict = iota
	driveSame
	driveDiffers
)

// driveCodeUnconfirmed is the code an API refusal carries until the request says the
// person has confirmed a drive that cannot be identified.
const driveCodeUnconfirmed = "drive_unconfirmed"

// driveRefusal is a refusal about the drive, with the code the page reads.
type driveRefusal struct {
	err  error
	code string
}

func (e *driveRefusal) Error() string { return e.err.Error() }
func (e *driveRefusal) Unwrap() error { return e.err }

// usableSerial is the serial when it can tell one drive from another, else "". Some
// drives and docks report nothing, all zeros or one character repeated.
func usableSerial(serial string) string {
	serial = strings.TrimSpace(serial)
	bare := []rune(strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -_.:", r) {
			return -1
		}
		return r
	}, serial))
	if len(bare) == 0 || strings.Trim(string(bare), "0") == "" || (len(bare) > 1 && strings.Trim(string(bare), string(bare[0])) == "") {
		return ""
	}
	return serial
}

// volumeKnown reports whether the volume has a drive identity on record.
func volumeKnown(v *Volume) bool {
	return usableSerial(v.Serial) != "" || strings.TrimSpace(v.PartitionID) != ""
}

// cannotConfirm reports whether nothing can show that a copy recorded on v is on v's
// drive: a drive volume with no identity on record. Discs and tape are not compared.
func cannotConfirm(v *Volume) bool { return v != nil && drivesApart(v) && !volumeKnown(v) }

// compareDrive compares a volume's recorded drive with the drive read behind a folder.
// The partition decides when both are known, because the serial is spelled differently by
// each system's tools; the serial is used only when a partition is missing. Two partitions
// of one disk differ.
func compareDrive(v *Volume, r DriveRead) driveVerdict {
	if !volumeKnown(v) || !r.known() {
		return driveUnknown
	}
	if same, known := partitionCompare(v.PartitionID, r.Part); known {
		if same {
			return driveSame
		}
		return driveDiffers
	}
	if vs := strings.TrimSpace(v.Serial); vs != "" && r.Serial != "" {
		if strings.EqualFold(vs, r.Serial) {
			return driveSame
		}
		return driveDiffers
	}
	return driveUnknown
}

// sameDriveRead reports whether two reads are the same drive, when they can be compared.
func sameDriveRead(a, b DriveRead) (same, known bool) {
	if s, k := partitionCompare(a.Part, b.Part); k {
		return s, true
	}
	if a.Serial != "" && b.Serial != "" {
		return strings.EqualFold(a.Serial, b.Serial), true
	}
	return false, false
}

// drivesApart reports whether the volume's drive has a serial or partition to compare:
// discs and tape have none, so they are not compared.
func drivesApart(v *Volume) bool {
	return v != nil && v.Label != "(unregistered)" && v.Kind != "OPTICAL" && v.Kind != "TAPE"
}

// systemRoot is a folder on the system disk.
func systemRoot() string {
	if d := os.Getenv("SystemDrive"); d != "" {
		return d + `\`
	}
	return "/"
}

// onSystemOrSource reports whether the drive read is the system disk or the disk of one
// of the source folders.
func onSystemOrSource(r DriveRead, sources []string) bool {
	for _, p := range append([]string{systemRoot()}, sources...) {
		if p == "" {
			continue
		}
		if same, known := sameDriveRead(r, readDrive(driveFolder(p))); known && same {
			return true
		}
	}
	return false
}

// assessDrive says what the drive read behind a folder means for the volume chosen:
// unconfirmed when it cannot be told, an error (a *driveRefusal) when it is another drive.
func (a *App) assessDrive(v *Volume, r DriveRead, sources []string) (unconfirmed bool, err error) {
	if !drivesApart(v) {
		return false, nil
	}
	if !r.known() {
		return true, nil
	}
	other := a.Store.VolumeByIdentity(r.Serial, r.Part)
	if other != nil && other.ID != v.ID {
		return false, wrongDrive(v, other, false)
	}
	if volumeKnown(v) {
		switch compareDrive(v, r) {
		case driveDiffers:
			return false, wrongDrive(v, nil, onSystemOrSource(r, sources))
		case driveSame:
			return false, nil
		}
		return true, nil
	}
	// A volume with no drive on record: what can still be told is that the folder is not
	// on the system disk or a source disk.
	if onSystemOrSource(r, sources) {
		return false, wrongDrive(v, nil, true)
	}
	return true, nil
}

// wrongDrive is the refusal for a folder on a drive that is not the volume's. other is
// the registered volume the folder is on, when it is one; onSystem says it is the system
// disk or a source disk, which is what a drive that is not plugged in looks like.
func wrongDrive(v, other *Volume, onSystem bool) error {
	switch {
	case other != nil:
		return &driveRefusal{code: "wrong_drive", err: refusal(
			fmt.Sprintf("This folder is on %s, not on %s.", other.Label, v.Label),
			"A copy written here would be recorded on the wrong drive.",
			fmt.Sprintf("Choose %s for this folder, or plug in %s and choose its folder. Nothing was written.", other.Label, v.Label),
			fmt.Errorf("this folder is on %q, but the volume you chose is %q. Nothing was written. Choose %q, or plug in %q and choose its folder", other.Label, v.Label, other.Label, v.Label))}
	case onSystem:
		return &driveRefusal{code: "wrong_drive", err: refusal(
			fmt.Sprintf("%s isn't plugged in.", v.Label),
			"This folder is on the system disk or the disk of your source files, so a copy written here would be recorded on the wrong drive.",
			fmt.Sprintf("Plug in %s and choose its folder. Nothing was written.", v.Label),
			fmt.Errorf("%s isn't plugged in: this folder is on the system disk or a source disk. Nothing was written. Plug in %s and choose its folder", v.Label, v.Label))}
	}
	return &driveRefusal{code: "wrong_drive", err: refusal(
		fmt.Sprintf("This folder isn't on %s.", v.Label),
		"It is on another drive, so a copy written here would be recorded on the wrong one.",
		fmt.Sprintf("Plug in %s and choose its folder, or choose the volume that belongs to this folder. Nothing was written.", v.Label),
		fmt.Errorf("this folder isn't on %q: it is on another drive. Nothing was written. Plug in %q and choose its folder", v.Label, v.Label))}
}

// unconfirmedRefusal asks about a drive that cannot be told apart.
func unconfirmedRefusal(label string) error {
	return &driveRefusal{code: driveCodeUnconfirmed, err: refusal(
		fmt.Sprintf("Obelisk can't tell if this folder is on %s.", label),
		"The drive does not report a serial number, or the volume has none on record, so Obelisk can't check that this folder is on that drive.",
		"Go on only if you are sure it is the right drive. The copy shows as \"drive not confirmed\", and does not count as offsite or a second kind of media until confirmed.",
		fmt.Errorf("the drive for %q can't be identified: no serial number is available to compare with the volume", label))}
}

// checkDriveMatch compares the folder's drive with the volume's before anything is
// written. It refuses a different drive, naming both. For a drive that cannot be told
// apart it returns unconfirmed, and the copy is stored as such. folder is where to read
// the drive (driveFolder of the destination).
func (a *App) checkDriveMatch(volumeID int, folder string, sources []string) (unconfirmed bool, r DriveRead, err error) {
	v := a.Store.Volume(volumeID)
	if !drivesApart(v) {
		return false, DriveRead{}, nil
	}
	r = driveReadFor(folder)
	unconfirmed, err = a.assessDrive(v, r, sources)
	return unconfirmed, r, err
}

// checkSpanDrive is checkDriveMatch for one tape or drive of a spanned set. A segment has
// no place for "drive not confirmed", so a drive that cannot be told is refused.
func (a *App) checkSpanDrive(volumeID int, folder string, sources []string) error {
	unconfirmed, _, err := a.checkDriveMatch(volumeID, folder, sources)
	if err != nil {
		return err
	}
	if unconfirmed {
		v := a.Store.Volume(volumeID)
		return &driveRefusal{code: "wrong_drive", err: refusal(
			fmt.Sprintf("Obelisk can't tell if this drive is %s.", v.Label),
			"A spanned set can't be kept with \"drive not confirmed\", so it is written only to a drive that can be checked.",
			fmt.Sprintf("Use a volume whose drive reports a serial number, or register %s from this drive first. Nothing was written.", v.Label),
			fmt.Errorf("the drive for %q can't be identified, and a spanned set can't record that. Nothing was written", v.Label))}
	}
	return nil
}

// driveDecide is what a request to write to folder under the volume asked for needs: an
// error when it is refused, unconfirmed when the person has to say go on, and the drive
// read.
func (a *App) driveDecide(volumeID int, newLabel, newKind, folder string, sources []string) (r DriveRead, unconfirmed bool, label string, err error) {
	if volumeID > 0 {
		v := a.Store.Volume(volumeID)
		if !drivesApart(v) {
			return DriveRead{}, false, "", nil
		}
		r = readDrive(folder)
		unconfirmed, err = a.assessDrive(v, r, sources)
		return r, unconfirmed, v.Label, err
	}
	if strings.TrimSpace(newLabel) == "" || !drivesApart(&Volume{Label: newLabel, Kind: newKind}) {
		return DriveRead{}, false, "", nil
	}
	r = readDrive(folder)
	if r.known() {
		if other := a.Store.VolumeByIdentity(r.Serial, r.Part); other != nil {
			return r, false, newLabel, &driveRefusal{code: "wrong_drive", err: refusal(
				fmt.Sprintf("This folder is on %s, which is already a volume.", other.Label),
				"A second volume for the same drive would count one drive twice.",
				fmt.Sprintf("Choose %s from the list instead of making a new volume. Nothing was written.", other.Label),
				fmt.Errorf("this folder is on %q, which is already a volume: choose it from the list instead of making %q. Nothing was written", other.Label, newLabel))}
		}
		return r, false, newLabel, nil
	}
	return r, true, newLabel, nil
}

// driveGate runs before a job starts. A different drive is refused. A drive that cannot be
// identified is refused with the code drive_unconfirmed until the request carries
// confirm_drive. It reports the drive read and whether the request may go on; when it may,
// the job is handed the reading.
func driveGate(w http.ResponseWriter, app *App, volumeID int, newLabel, newKind, folder string, sources []string, confirmed bool) (DriveRead, bool) {
	forgetGateRead(folder)
	r, unconfirmed, label, err := app.driveDecide(volumeID, newLabel, newKind, folder, sources)
	if err == nil && unconfirmed && !confirmed {
		err = unconfirmedRefusal(label)
	}
	if err != nil {
		code := "wrong_drive"
		var dr *driveRefusal
		if errors.As(err, &dr) {
			code = dr.code
		}
		jsonErrCode(w, 409, err, code)
		return r, false
	}
	rememberGateRead(folder, r)
	return r, true
}

// drivePrecheck is driveGate for the gated operations (write over, re-write), which
// answer with an error instead of a response.
func (a *App) drivePrecheck(volumeID int, newLabel, newKind, folder string, sources []string, confirmed bool) error {
	_, unconfirmed, label, err := a.driveDecide(volumeID, newLabel, newKind, folder, sources)
	if err == nil && unconfirmed && !confirmed {
		err = unconfirmedRefusal(label)
	}
	return err
}

// jsonErrCode is jsonErr with a code the page reads.
func jsonErrCode(w http.ResponseWriter, status int, err error, code string) {
	body := map[string]any{}
	for k, v := range refusalBody(err) {
		body[k] = v
	}
	body["code"] = code
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// volumeAsked is the volume a request names: an existing volume_id, or the label of a
// volume about to be made from new_volume.
func volumeAsked(b map[string]any) (id int, newLabel string, kind string) {
	if id = int(f(b, "volume_id")); id > 0 {
		return id, "", ""
	}
	if nv, ok := b["new_volume"].(map[string]any); ok {
		return 0, s(nv, "label"), normalizeKind(s(nv, "kind"))
	}
	return 0, "", ""
}

// adoptDrive runs before a drive or folder is adopted into a volume. A folder on a drive
// that is not the volume's is refused, as for a write. The volume's own drive is never
// replaced by the one read; a volume with no drive on record and no copies yet (one just
// made) takes the drive adopted from, and an older one learns its drive only when a check
// reads a copy's ID on it (confirmDriveLocked).
func (a *App) adoptDrive(vol *Volume, mountPath string) error {
	if !drivesApart(vol) {
		return nil
	}
	r := readDrive(driveFolder(mountPath))
	if volumeKnown(vol) {
		_, err := a.assessDrive(vol, r, nil)
		return err
	}
	// No drive on record: adopting from the system disk is allowed (a loose folder), but a
	// drive another volume holds is not this volume.
	if other := a.Store.VolumeByIdentity(r.Serial, r.Part); r.known() && other != nil && other.ID != vol.ID {
		return wrongDrive(vol, other, false)
	}
	for _, c := range a.Store.Chunks(0) {
		for _, cp := range c.Copies {
			if cp.VolumeID == vol.ID {
				return nil
			}
		}
	}
	if _, changed := a.resolveVolumeIdentity(vol, mountPath); changed {
		a.Store.UpdateVolume(vol)
	}
	return nil
}
