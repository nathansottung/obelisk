package main

// damaged_outcome.go: the one place that turns what a check met into what it means.
//
//	Met                                                              Outcome
//	hash right                                                       passed
//	read in full, hash wrong                                         failed
//	the drive reports a read error on the data (CRC, sector not      failed, "the drive reported an error";
//	  found, I/O device error, EIO) while the root still answers       never "damaged"; par2 is not asked
//	locked, permission refused, root gone, not answering, or a root  not checked: nothing is recorded
//	  with no entries at all
//	file gone, and the nearest existing folder at or below the       failed, "gone"
//	  known root can be read
//	any other error                                                  not checked, with the system's text
//
// A check is recorded only when its outcome is passed or failed.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	outPassed     = "passed"
	outFailed     = "failed"
	outNotChecked = "not_checked"
)

// Why a check failed.
const (
	failMismatch  = "mismatch"   // read in full and the hash was wrong
	failGone      = "gone"       // the file is gone from a folder that can be read
	failReadError = "read_error" // the drive reported an error reading the data
)

// driveReadErrorText is what is said of a copy the drive could not read. It is not damage
// that par2 can be asked about: the drive itself is unreliable.
const driveReadErrorText = "The drive reported an error reading this copy, so it cannot be relied on. Restore from another copy, or try again on another port or cable."

// checkOutcome is what a check met, as one answer.
type checkOutcome struct {
	Kind   string // outPassed, outFailed or outNotChecked
	Reason string // for outFailed: failMismatch, failGone or failReadError
	Text   string // one sentence for a failed or unchecked copy
	SysErr string // the system's own text, when there was an error
}

func (o checkOutcome) Passed() bool     { return o.Kind == outPassed }
func (o checkOutcome) Failed() bool     { return o.Kind == outFailed }
func (o checkOutcome) NotChecked() bool { return o.Kind == outNotChecked }

// checkMeet is what a check did and met.
type checkMeet struct {
	// Read reads the file once: whether the data read matched the catalog, and the error
	// that stopped the read, if one did. It is called again once when the drive reports a
	// read error.
	Read func() (matches bool, err error)
	File string // the file that was read
	Root string // the known root: the drive's mount, or the folder the check was pointed at
	// GoneOK says a missing file may be called "gone": only where the caller knows which
	// copy the folder is. Otherwise a missing file is a check that could not be made.
	GoneOK bool
	// Retry is shared by the files of one check; nil for a check of one file.
	Retry *driveRetry
}

// readFault is a test seam: the error to report for a file a check is about to read, or nil.
var readFault func(path string) error

func faultFor(path string) error {
	if readFault == nil {
		return nil
	}
	return readFault(path)
}

// rootAnswers says whether the known root can be listed and holds something. A drive
// that is pulled, not answering, or a mount point left empty does not.
func rootAnswers(root string) bool {
	if root == "" {
		return false
	}
	es, err := os.ReadDir(root)
	return err == nil && len(es) > 0
}

// nearestReadable walks up from the file's folder to the nearest folder that exists, no
// higher than the root, and says whether that folder can be read. A subfolder that was
// deleted whole is found by its parent.
func nearestReadable(file, root string) bool {
	root = filepath.Clean(root)
	for dir := filepath.Dir(filepath.Clean(file)); ; dir = filepath.Dir(dir) {
		if rel, err := filepath.Rel(root, dir); err != nil || strings.HasPrefix(rel, "..") {
			return false
		}
		if _, err := os.Stat(dir); err == nil {
			return folderReadable(dir)
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// driveRetryWait is how long a check waits after the drive reports a read error before it reads
// again and looks at the root: a drive that is going away has gone by then. A variable so tests
// do not wait.
var driveRetryWait = 2 * time.Second

// driveWaitCap is the most one check waits in all, whatever driveRetryWait is: one pause for a
// check of one file, and the sum of the pauses for a check that reads many.
var driveWaitCap = 10 * time.Second

// sleepFn is time.Sleep, so a test can count the waits instead of timing them.
var sleepFn = time.Sleep

// driveRetry is shared by the reads of one check that reads many files. Once a file has
// failed twice with a drive error the drive is known to be dying: later files are read once,
// with no wait and no retry, so a check of 100,000 files does not wait 2 seconds for each.
// waited adds up the pauses; once it reaches driveWaitCap a flaky drive is read again at
// once, with no pause.
type driveRetry struct {
	dying  bool
	waited time.Duration
}

// decideCheck is the one function every check of a copy uses to say what it met.
func decideCheck(m checkMeet) checkOutcome {
	matches, err := m.Read()
	firstDriveErr := err != nil && isDriveReadError(err) && (m.Retry == nil || !m.Retry.dying)
	if firstDriveErr {
		pause := min(driveRetryWait, driveWaitCap)
		if m.Retry != nil {
			pause = max(0, min(pause, driveWaitCap-m.Retry.waited))
			m.Retry.waited += pause
		}
		if pause > 0 {
			sleepFn(pause)
		}
		matches, err = m.Read() // once more: a loose cable is not a bad drive
		if m.Retry != nil && err != nil && isDriveReadError(err) {
			m.Retry.dying = true
		}
	}
	sys := ""
	if err != nil {
		sys = err.Error()
	}
	switch {
	case firstDriveErr && err != nil && !isDriveReadError(err):
		// The drive reported an error and then something else: it is going away, or being
		// used by another program. Nothing is known of the data.
		return checkOutcome{Kind: outNotChecked, Text: couldNotRead, SysErr: sys}
	case err == nil && matches:
		return checkOutcome{Kind: outPassed}
	case err == nil:
		return checkOutcome{Kind: outFailed, Reason: failMismatch, Text: "The data read does not match the catalog."}
	case !rootAnswers(m.Root):
		return checkOutcome{Kind: outNotChecked, Text: couldNotRead, SysErr: sys}
	case isDriveReadError(err):
		return checkOutcome{Kind: outFailed, Reason: failReadError, Text: driveReadErrorText, SysErr: sys}
	case errors.Is(err, fs.ErrNotExist) && m.GoneOK && nearestReadable(m.File, m.Root):
		return checkOutcome{Kind: outFailed, Reason: failGone, Text: "The file is gone from this copy, though the folder can be read.", SysErr: sys}
	}
	// Locked, refused, gone where nothing says which copy this is, or an error nobody
	// listed: the check could not be made.
	return checkOutcome{Kind: outNotChecked, Text: couldNotRead, SysErr: sys}
}
