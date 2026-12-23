package main

// drive_match.go: a copy is recorded on the volume the person chose only when the
// folder it was written to is on that volume's drive.
//
// The drive behind a folder is read as a serial number and a partition ID (driveSerialAt
// and partitionIDAt). A volume keeps the same two. Three answers follow:
//   - the same: go on;
//   - different: refuse before a byte is written, and name both drives;
//   - unknown (a bridge hides the serial, or the volume has none recorded): the page
//     asks once and sends the request again with confirm_drive; the copy is then
//     stored as "drive not confirmed". Credit counts as for any other copy.
//
// Discs and tape have no serial and keep their own rules.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type driveVerdict int

const (
	driveUnknown driveVerdict = iota
	driveSame
	driveDiffers
)

// driveCodeUnconfirmed is the code an API refusal carries until the request says the
// person has confirmed a drive that cannot be identified.
const driveCodeUnconfirmed = "drive_unconfirmed"

// volumeKnown reports whether the volume has a drive identity on record.
func volumeKnown(v *Volume) bool {
	return strings.TrimSpace(v.Serial) != "" || strings.TrimSpace(v.PartitionID) != ""
}

// compareDrive compares a volume's recorded drive with the drive read behind a folder.
func compareDrive(v *Volume, serial, part string) driveVerdict {
	serial, part = strings.TrimSpace(serial), strings.TrimSpace(part)
	if !volumeKnown(v) || (serial == "" && part == "") {
		return driveUnknown
	}
	vs := strings.TrimSpace(v.Serial)
	same, differs := false, false
	if ps, known := partitionCompare(v.PartitionID, part); known {
		same, differs = ps, !ps
	}
	if vs != "" && serial != "" {
		if strings.EqualFold(vs, serial) {
			same = true
		} else {
			differs = true
		}
	}
	switch {
	case differs:
		return driveDiffers
	case same:
		return driveSame
	}
	return driveUnknown
}

// drivesApart reports whether the volume's drive has a serial or partition to compare:
// discs and tape have none, so they are not compared.
func drivesApart(v *Volume) bool {
	return v != nil && v.Label != "(unregistered)" && v.Kind != "OPTICAL" && v.Kind != "TAPE"
}

// checkDriveMatch compares the folder's drive with the volume's before anything is
// written. It refuses a different drive, naming both. For a drive that cannot be told
// apart it returns unconfirmed, and the copy is stored as such.
func (a *App) checkDriveMatch(volumeID int, target string) (unconfirmed bool, err error) {
	v := a.Store.Volume(volumeID)
	if !drivesApart(v) {
		return false, nil
	}
	serial, part := driveSerialAt(target), partitionIDAt(target)
	switch compareDrive(v, serial, part) {
	case driveDiffers:
		return false, a.wrongDriveError(v, serial, part)
	case driveSame:
		return false, nil
	}
	return true, nil
}

// wrongDriveError says which drive the folder is on, when that drive is registered, and
// otherwise that the chosen volume is not plugged in.
func (a *App) wrongDriveError(v *Volume, serial, part string) error {
	if other := a.Store.VolumeByIdentity(serial, part); other != nil && other.ID != v.ID {
		return refusal(fmt.Sprintf("This folder is on %s, not on %s.", other.Label, v.Label),
			"A copy written here would be recorded on the wrong drive.",
			fmt.Sprintf("Choose %s for this folder, or plug in %s and choose its folder. Nothing was written.", other.Label, v.Label),
			fmt.Errorf("this folder is on %q, but the volume you chose is %q. Nothing was written. Choose %q, or plug in %q and choose its folder", other.Label, v.Label, other.Label, v.Label))
	}
	return refusal(fmt.Sprintf("%s isn't plugged in.", v.Label),
		"This folder is on another drive, so a copy written here would be recorded on the wrong one.",
		fmt.Sprintf("Plug in %s and choose its folder. Nothing was written.", v.Label),
		fmt.Errorf("%s isn't plugged in: this folder is on another drive. Nothing was written. Plug in %s and choose its folder", v.Label, v.Label))
}

// driveGate runs before a job starts. A different drive is refused. A drive that cannot
// be identified is refused with the code drive_unconfirmed until the request carries
// confirm_drive. volumeID is the volume chosen; newLabel names one that is about to be
// made (volumeID 0). It reports whether the request may go on.
func driveGate(w http.ResponseWriter, app *App, volumeID int, newLabel, newKind, target string, confirmed bool) bool {
	label, unknown := newLabel, false
	if volumeID > 0 {
		v := app.Store.Volume(volumeID)
		if !drivesApart(v) {
			return true
		}
		label = v.Label
		if _, err := app.checkDriveMatch(volumeID, target); err != nil {
			jsonErrCode(w, 409, err, "wrong_drive")
			return false
		}
		serial, part := driveSerialAt(target), partitionIDAt(target)
		unknown = compareDrive(v, serial, part) == driveUnknown
	} else if strings.TrimSpace(newLabel) != "" && drivesApart(&Volume{Label: newLabel, Kind: newKind}) {
		unknown = driveSerialAt(target) == "" && partitionIDAt(target) == ""
	} else {
		return true
	}
	if !unknown || confirmed {
		return true
	}
	jsonErrCode(w, 409, refusal(fmt.Sprintf("Obelisk can't tell if this folder is on %s.", label),
		"The drive does not report a serial number, or the volume has none on record, so it can't check that this folder is on that drive.",
		"Go on only if you are sure it is the right drive. The copy is kept, and shows as \"drive not confirmed\".",
		fmt.Errorf("the drive for %q can't be identified: no serial number is available to compare with the volume", label)), driveCodeUnconfirmed)
	return false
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

// markMirrorDrive sets "drive not confirmed" on the archive's mirror copies at path on
// the volume, as the last write left them.
func (a *App) markMirrorDrive(collectionID, volumeID int, path string, unconfirmed bool) {
	for _, c := range a.Store.Chunks(collectionID) {
		if c.Mirror {
			a.Store.SetCopyDriveMark(c, volumeID, path, unconfirmed)
		}
	}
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
