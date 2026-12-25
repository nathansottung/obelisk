package main

// drive_match.go: a copy is recorded on the volume the person chose only when the
// folder it was written to is on that volume's drive. The rules are all here, and every
// path that records, checks or counts a copy on a volume uses them.
//
// Comparing (compareIdentity). A drive is read as a serial number and a partition ID
// (driveSerialAt and partitionIDAt); a volume keeps the same two. A serial that is all
// zeros or one character repeated counts as none. When both partition IDs are known they
// decide, except that equal partitions with two serials that differ cannot be told
// (a cloned drive, or a dock that reports its own serial). Without both partitions the
// serials decide, and a serial that more than one volume holds cannot be told.
//
// Recording a copy (assessDrive): a different drive is refused; a folder on the system
// disk, a source disk or another volume's drive is refused; a drive that cannot be told
// is asked about once and the copy is stored "drive not confirmed". Such a copy counts as
// a copy, but not toward offsite or a second kind of media (dimsFromCopies).
//
// Checking a copy (store_copies.go, judgeCheckedCopyLocked): a check never clears the
// mark unless the whole copy was read on a drive that matches the volume, and a volume
// learns its drive from a check only when every current copy on it was found, by copy ID,
// on the drive read.
//
// Discs and tape have no drive identity to compare: only the system disk, source disk
// and other-volume rules apply to them. A spanned set has no place to keep the mark, so
// it refuses a drive that cannot be told instead of asking.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// DriveRead is the serial and partition ID read behind a folder; "" for each one that
// could not be read.
type DriveRead struct{ Serial, Part string }

// known reports whether the read can tell this drive from any other.
func (r DriveRead) known() bool {
	return usableSerial(r.Serial) != "" || strings.TrimSpace(r.Part) != ""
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

// compareIdentity is the one comparison of two drive identities. bySerial says the
// serials decided it because a partition ID was missing.
func compareIdentity(aSerial, aPart, bSerial, bPart string) (verdict driveVerdict, bySerial bool) {
	as, bs := usableSerial(aSerial), usableSerial(bSerial)
	serials := as != "" && bs != ""
	if same, known := partitionCompare(aPart, bPart); known {
		switch {
		case !same:
			return driveDiffers, false
		case serials && !strings.EqualFold(as, bs):
			return driveUnknown, false
		}
		return driveSame, false
	}
	switch {
	case !serials:
		return driveUnknown, false
	case strings.EqualFold(as, bs):
		return driveSame, true
	}
	return driveDiffers, true
}

// compareDrive compares a volume's recorded drive with the drive read behind a folder.
func compareDrive(v *Volume, r DriveRead) driveVerdict {
	d, _ := compareIdentity(v.Serial, v.PartitionID, r.Serial, r.Part)
	return d
}

// judgeDrive is what the registered volumes say of a drive read, for the volume v.
// other is another volume the drive read is, when v is not shown to be it. A drive that
// fits v and another volume equally cannot be told. v may be a volume not yet made (ID 0).
func judgeDrive(vols []*Volume, v *Volume, r DriveRead) (verdict driveVerdict, other *Volume) {
	verdict, bySerial := compareIdentity(v.Serial, v.PartitionID, r.Serial, r.Part)
	own := verdict
	for _, w := range vols {
		if w.ID == v.ID || !drivesApart(w) {
			continue
		}
		fit, fitBySerial := compareIdentity(w.Serial, w.PartitionID, r.Serial, r.Part)
		if fit != driveSame {
			continue
		}
		if own != driveSame {
			if other == nil || !fitBySerial {
				other = w
			}
		} else if bySerial || !fitBySerial {
			verdict = driveUnknown
		}
	}
	return verdict, other
}

// sameDisk reports whether two reads are on one disk: the same serial, whatever the
// partition, or the same partition ID.
func sameDisk(a, b DriveRead) bool {
	if as, bs := usableSerial(a.Serial), usableSerial(b.Serial); as != "" && strings.EqualFold(as, bs) {
		return true
	}
	same, known := partitionCompare(a.Part, b.Part)
	return known && same
}

// sameRead reports whether two reads of one folder found the same drive.
func sameRead(a, b DriveRead) bool {
	return strings.EqualFold(usableSerial(a.Serial), usableSerial(b.Serial)) &&
		strings.EqualFold(strings.TrimSpace(a.Part), strings.TrimSpace(b.Part))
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
	return onDiskOf(r, append([]string{systemRoot()}, sources...), readDrive)
}

// onDiskOf reports whether the drive read is the disk of one of the folders.
func onDiskOf(r DriveRead, folders []string, read func(string) DriveRead) bool {
	if !r.known() {
		return false
	}
	for _, p := range folders {
		if p != "" && sameDisk(r, read(driveFolder(p))) {
			return true
		}
	}
	return false
}

// assessDrive says what recording a copy on the volume v, from a folder whose drive reads
// as r, means: unconfirmed when the drive cannot be told, an error (a *driveRefusal) when
// the copy must not be recorded. v may be a volume not yet made (ID 0).
func (a *App) assessDrive(v *Volume, r DriveRead, sources []string, adopting ...bool) (unconfirmed bool, err error) {
	if v == nil || v.Label == "(unregistered)" {
		return false, nil // no volume is named, so there is none to be on
	}
	verdict, other := judgeDrive(a.Store.Volumes(), v, r)
	disc := !drivesApart(v)
	if other != nil {
		return false, wrongDrive(v, other, false)
	}
	if (disc || verdict != driveSame) && onSystemOrSource(r, sources) {
		// The routes refuse this. Adopting reads files already there, so the functions
		// behind them keep the record and mark it.
		if len(adopting) > 0 && adopting[0] {
			return !disc, nil
		}
		return false, wrongDrive(v, nil, true)
	}
	switch {
	case disc:
		return false, nil
	case verdict == driveDiffers:
		return false, wrongDrive(v, nil, false)
	}
	// A volume about to be made takes the drive read, when it can be read.
	if v.ID == 0 && r.known() {
		return false, nil
	}
	return verdict != driveSame, nil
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

// unconfirmedWhy says why a drive cannot be told, and unconfirmedTodo what going on means.
const (
	unconfirmedWhy  = "The drive does not report a serial number that tells it apart, or the volume has none on record, so Obelisk can't check that this folder is on that drive."
	unconfirmedTodo = "Go on only if you are sure it is the right drive. The copy shows as \"drive not confirmed\", and does not count as offsite or a second kind of media. To confirm it later, use \"Detect drive identity…\" on the volume page, then Verify the drive."
)

// unconfirmedRefusal asks about a drive that cannot be told apart.
func unconfirmedRefusal(label string) error {
	return &driveRefusal{code: driveCodeUnconfirmed, err: refusal(
		fmt.Sprintf("Obelisk can't tell if this folder is on %s.", label),
		unconfirmedWhy,
		unconfirmedTodo,
		fmt.Errorf("the drive for %q can't be identified: no serial number is available to compare with the volume", label))}
}

// unconfirmedTargets is unconfirmedRefusal for several mirror targets, naming each.
func unconfirmedTargets(asked []string) error {
	list := strings.Join(asked, "; ")
	return &driveRefusal{code: driveCodeUnconfirmed, err: refusal(
		fmt.Sprintf("Obelisk can't tell if each of these folders is on its volume's drive: %s.", list),
		unconfirmedWhy,
		unconfirmedTodo,
		fmt.Errorf("these drives can't be identified: %s", list))}
}

// checkDriveMatch reads the drive of folder and compares it with the volume's before
// anything is written. It refuses a different drive, naming both. For a drive that cannot
// be told apart it returns unconfirmed, and the copy is stored as such. folder is where
// to read the drive (driveFolder of the destination).
func (a *App) checkDriveMatch(volumeID int, folder string, sources []string, adopting ...bool) (unconfirmed bool, r DriveRead, err error) {
	v := a.Store.Volume(volumeID)
	if v == nil || v.Label == "(unregistered)" {
		return false, DriveRead{}, nil
	}
	r = readDrive(folder)
	unconfirmed, err = a.assessDrive(v, r, sources, adopting...)
	return unconfirmed, r, err
}

// recheckDrive reads the folder's drive again, once the job has the destination open and
// again just before it records, so a drive swapped during the job earns no credit. start
// is what the job read first. A read that lost a value is tried once more, and the two
// reads are compared as any two drives are, so one failed read throws nothing away.
func (a *App) recheckDrive(volumeID int, folder string, sources []string, start DriveRead, adopting ...bool) error {
	v := a.Store.Volume(volumeID)
	if v == nil || v.Label == "(unregistered)" {
		return nil
	}
	now, same := readAgain(driveFolder(folder), start)
	_, err := a.assessDrive(v, now, sources, adopting...)
	if same && err == nil {
		return nil
	}
	on := ""
	if _, other := judgeDrive(a.Store.Volumes(), v, now); other != nil {
		on = fmt.Sprintf(" This folder is now on %s.", other.Label)
	}
	return &driveRefusal{code: "wrong_drive", err: refusal(
		fmt.Sprintf("The drive changed while Obelisk was copying to %s.%s", v.Label, on),
		"The folder is no longer on the drive the job started on, so no copy was recorded.",
		fmt.Sprintf("Plug in %s, then run the job again.", v.Label),
		fmt.Errorf("the drive changed while copying to %q: no copy was recorded.%s Plug in %q and run the job again", v.Label, on, v.Label))}
}

// readAgain reads folder's drive once more and reports whether it is still the one read
// as start. A read that lost a value is tried once more. A start that read nothing
// cannot be told from any drive; it is no evidence of a change. The caller records with
// start, so such a job clears no mark and learns no drive.
func readAgain(folder string, start DriveRead) (now DriveRead, same bool) {
	now = readDrive(folder)
	if start.Serial != "" && now.Serial == "" || start.Part != "" && now.Part == "" {
		again := readDrive(folder)
		if now.Serial == "" {
			now.Serial = again.Serial
		}
		if now.Part == "" {
			now.Part = again.Part
		}
	}
	d, _ := compareIdentity(start.Serial, start.Part, now.Serial, now.Part)
	return now, !start.known() || sameRead(start, now) || d == driveSame
}

// driveChangedSkip is why a mirror read while its drive changed is not checked.
const driveChangedSkip = "Not checked: the drive changed while it was read. Plug the drive back in and check it again."

// checkSpanDrive is checkDriveMatch for one tape or drive of a spanned set. A segment has
// no place for "drive not confirmed", so a drive that cannot be told is refused.
func (a *App) checkSpanDrive(volumeID int, folder string, sources []string) (DriveRead, error) {
	unconfirmed, r, err := a.checkDriveMatch(volumeID, folder, sources)
	if err == nil && unconfirmed {
		err = spanCannotTell(a.Store.Volume(volumeID).Label)
	}
	return r, err
}

func spanCannotTell(label string) error {
	return &driveRefusal{code: "wrong_drive", err: refusal(
		fmt.Sprintf("Obelisk can't tell if this drive is %s.", label),
		"A spanned set can't be kept with \"drive not confirmed\", so it is written only to a drive that can be checked.",
		fmt.Sprintf("Use \"Detect drive identity…\" on the %s volume page with its drive plugged in, or use a drive that reports a serial number. Nothing was written.", label),
		fmt.Errorf("the drive for %q can't be identified, and a spanned set can't record that. Nothing was written", label))}
}

// driveDecide is what a request to write to folder under the volume asked for needs: an
// error when it is refused, unconfirmed when the person has to say go on, and the drive
// read.
func (a *App) driveDecide(volumeID int, newLabel, newKind, folder string, sources []string) (r DriveRead, unconfirmed bool, label string, err error) {
	v := a.Store.Volume(volumeID)
	if volumeID <= 0 && strings.TrimSpace(newLabel) != "" {
		v = &Volume{Label: newLabel, Kind: newKind}
	}
	if v == nil || v.Label == "(unregistered)" {
		return DriveRead{}, false, "", nil
	}
	r = readDrive(folder)
	unconfirmed, err = a.assessDrive(v, r, sources)
	return r, unconfirmed, v.Label, err
}

// dockFolderRefusal refuses, before a docked drive is read, a folder on the system disk
// or a source disk: what is there is not on another drive.
func (a *App) dockFolderRefusal(mount string) error {
	if !onSystemOrSource(readDrive(driveFolder(mount)), a.allSources()) {
		return nil
	}
	return &driveRefusal{code: "wrong_drive", err: refusal(
		"This folder is on the system disk or the disk of your source files.",
		"A copy there is lost together with the originals, so it is not recorded.",
		"Choose the folder of the docked drive. Nothing was recorded.",
		fmt.Errorf("%s is on the system disk or the disk of your source files, so it cannot be recorded as a copy on another drive. Nothing was recorded", mount))}
}

// driveGate runs before a job starts. A different drive is refused. A drive that cannot be
// identified is refused with the code drive_unconfirmed until the request carries
// confirm_drive. It reports the drive read and whether the request may go on.
func driveGate(w http.ResponseWriter, app *App, volumeID int, newLabel, newKind, folder string, sources []string, confirmed bool) (DriveRead, bool) {
	r, unconfirmed, label, err := app.driveDecide(volumeID, newLabel, newKind, folder, sources)
	if err == nil && unconfirmed && !confirmed {
		err = unconfirmedRefusal(label)
	}
	if err != nil {
		driveErr(w, err, nil)
		return r, false
	}
	return r, true
}

// driveErr answers a drive refusal with its code; extra adds fields the page reads.
func driveErr(w http.ResponseWriter, err error, extra map[string]any) {
	code := "wrong_drive"
	var dr *driveRefusal
	if errors.As(err, &dr) {
		code = dr.code
	}
	jsonErrCode(w, 409, err, code, extra)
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

// allSources is every registered source folder.
func (a *App) allSources() []string {
	var out []string
	for _, c := range a.Store.Collections() {
		out = append(out, a.sourceFolders(c.ID)...)
	}
	return out
}

// markedCopiesTeach says whether a check may learn a volume's drive from copies marked
// "drive not confirmed". Set it to false to stop that.
const markedCopiesTeach = true

// driveRun is what one job's checks share, so that each folder, the system disk and
// each source folder is read once, and what the job has to say about drives.
type driveRun struct {
	reads map[string]DriveRead
	ids   map[string][2]string // a package folder's copy ID and its state
	note  []string             // drives recorded for volumes
}

func (d *driveRun) read(path string) DriveRead {
	r, ok := d.reads[path]
	if !ok {
		if d.reads == nil {
			d.reads = map[string]DriveRead{}
		}
		r = readDrive(path)
		d.reads[path] = r
	}
	return r
}

func (d *driveRun) copyID(c *Chunk, dir string) (string, string) {
	v, ok := d.ids[dir]
	if !ok {
		if d.ids == nil {
			d.ids = map[string][2]string{}
		}
		v[0], v[1] = copyIDAt(c, dir)
		d.ids[dir] = v
	}
	return v[0], v[1]
}

// addTo puts what the job recorded about drives into its result.
func (d *driveRun) addTo(res map[string]any) {
	if len(d.note) > 0 && res != nil {
		res["drive_note"] = strings.Join(d.note, " ")
	}
}

// driveWords names a drive in a sentence.
func driveWords(serial, part string) string {
	var out []string
	if serial != "" {
		out = append(out, "serial "+serial)
	}
	if part != "" {
		out = append(out, "partition "+part)
	}
	if len(out) == 0 {
		return "no serial number or partition ID"
	}
	return strings.Join(out, ", ")
}

// checkFacts reads what a check's judgement needs of the drives (judgeCheckedCopyLocked),
// outside the catalog lock. Only a volume with no identity needs any of it: whether the
// drive read is the system or a source disk, and whether the volume may learn it. This
// is the one place a check decides that a volume learns its drive.
func (a *App) checkFacts(c *Chunk, at *CopyAt, run *driveRun) {
	r := DriveRead{Serial: at.Serial, Part: at.Partition}
	if !r.known() {
		return
	}
	unknown := map[int]*Volume{}
	for _, cp := range a.Store.currentCopiesOf(c) {
		if v := a.Store.Volume(cp.VolumeID); v != nil && cannotConfirm(v) {
			unknown[v.ID] = v
		}
	}
	if len(unknown) == 0 {
		return
	}
	at.SystemDisk = onDiskOf(r, append([]string{systemRoot()}, a.allSources()...), run.read)
	if at.SystemDisk || at.IDState != "ok" {
		return
	}
	var vol *Volume
	for _, cp := range a.Store.copiesOfID(c, at.CopyID) {
		if v := unknown[cp.VolumeID]; v != nil {
			vol = v
		}
	}
	if vol == nil || a.anotherVolumeIs(vol, r) {
		return
	}
	for _, ch := range a.Store.Chunks(0) {
		for _, held := range a.Store.copiesOn(ch, vol.ID) {
			// Each current copy must be found, by its ID, on the drive read. A mirror or
			// a spanned set carries no ID that shows it, so only the user can record the
			// drive of a volume holding one.
			dir := held.Path
			if ch.ID == c.ID && held.CopyID == at.CopyID {
				dir = at.Path
			}
			if held.CopyID == "" || len(held.Segments) > 0 || ch.Mirror || held.DriveUnconfirmed && !markedCopiesTeach {
				return
			}
			if id, state := run.copyID(ch, dir); state != "ok" || id != held.CopyID || !sameRead(r, run.read(dir)) {
				return
			}
		}
	}
	at.LearnVolume = vol.ID
}

// noteLearned says which drive a check just recorded for a volume.
func (a *App) noteLearned(at CopyAt, run *driveRun) {
	v := a.Store.Volume(at.LearnVolume)
	if at.LearnVolume == 0 || v == nil || !volumeKnown(v) {
		return
	}
	note := fmt.Sprintf("Recorded the drive for %s: %s. If that is not %s, use \"Detect drive identity…\" on its volume page.", v.Label, driveWords(v.Serial, v.PartitionID), v.Label)
	run.note = append(run.note, note)
	a.Store.Log("volume", note)
}

// creditCopyCheck is the store's CreditCopyCheck with the drive facts read.
func (a *App) creditCopyCheck(c *Chunk, at CopyAt, ok bool, level string, run *driveRun) int {
	a.checkFacts(c, &at, run)
	n := a.Store.CreditCopyCheck(c, at, ok, level)
	a.noteLearned(at, run)
	return n
}

// jsonErrCode is jsonErr with a code the page reads.
func jsonErrCode(w http.ResponseWriter, status int, err error, code string, extra map[string]any) {
	body := map[string]any{}
	for k, v := range extra {
		body[k] = v
	}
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

// dockDriveUnsure reports whether a docked drive's copy is "drive not confirmed": the
// volume has no identity, the drive read cannot be shown to be it, or another volume has
// the same identity or partition.
func (a *App) dockDriveUnsure(vol *Volume, read DriveRead) bool {
	if !drivesApart(vol) {
		return false
	}
	if !volumeKnown(vol) || read.known() && compareDrive(vol, read) != driveSame {
		return true
	}
	if verdict, _ := judgeDrive(a.Store.Volumes(), vol, DriveRead{vol.Serial, vol.PartitionID}); verdict != driveSame {
		return true
	}
	for _, w := range a.Store.Volumes() {
		if same, known := partitionCompare(vol.PartitionID, w.PartitionID); w.ID != vol.ID && drivesApart(w) && known && same {
			return true
		}
	}
	return false
}

// identityRefusal refuses a drive identity the user asks to record on v: the system
// disk, or a drive another volume already is, which would count one drive twice.
func (a *App) identityRefusal(v *Volume) error {
	r := DriveRead{Serial: v.Serial, Part: v.PartitionID}
	if !drivesApart(v) || !r.known() {
		return nil
	}
	for _, w := range a.Store.Volumes() {
		if w.ID == v.ID || !drivesApart(w) {
			continue
		}
		if fit, _ := compareIdentity(w.Serial, w.PartitionID, r.Serial, r.Part); fit == driveSame {
			return &driveRefusal{code: "wrong_drive", err: refusal(
				fmt.Sprintf("This drive is already recorded on %s.", w.Label),
				"Two volumes for one drive would count one drive twice.",
				fmt.Sprintf("Use %s for this drive, or plug in the drive for %s. Nothing was changed.", w.Label, v.Label),
				fmt.Errorf("this drive is already recorded on %q. Nothing was changed", w.Label))}
		}
	}
	if onSystemOrSource(r, nil) {
		return &driveRefusal{code: "wrong_drive", err: refusal(
			"This folder is on the system disk.",
			"A copy there is not on another drive.",
			fmt.Sprintf("Plug in the drive for %s and choose its folder. Nothing was changed.", v.Label),
			fmt.Errorf("this folder is on the system disk, so it cannot be recorded as %q. Nothing was changed", v.Label))}
	}
	return nil
}

// anotherVolumeIs reports whether a volume other than v is the drive read.
func (a *App) anotherVolumeIs(v *Volume, r DriveRead) bool {
	for _, w := range a.Store.Volumes() {
		if w.ID != v.ID && drivesApart(w) {
			if fit, _ := compareIdentity(w.Serial, w.PartitionID, r.Serial, r.Part); fit == driveSame {
				return true
			}
		}
	}
	return false
}

// recordableDrive reports whether the drive read may be recorded as the volume's: it can
// be told from others, it is no other volume's, and it is not the system disk or a source
// disk.
func (a *App) recordableDrive(v *Volume, r DriveRead, sources []string) bool {
	return drivesApart(v) && r.known() && !onSystemOrSource(r, sources) && !a.anotherVolumeIs(v, r)
}
