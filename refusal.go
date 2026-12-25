package main

import (
	"errors"
	"fmt"
	"strings"
)

// A refusal the page shows says three things in three short lines: what happened, why
// it matters and what to do. The API sends them as what, why and todo, and keeps the
// technical text as detail. The "error" field still holds the one sentence it always
// held, so a reader of that field sees no change. What is refused, and when, is not
// decided here.
type shapedError struct {
	what, why, todo string
	err             error
}

func (e *shapedError) Error() string { return e.err.Error() }
func (e *shapedError) Unwrap() error { return e.err }

// refusal wraps err with the three lines. err's own text is kept as the detail.
func refusal(what, why, todo string, err error) error {
	return &shapedError{what: what, why: why, todo: todo, err: err}
}

// refusalBody is the JSON body for err: always "error", and the three lines plus the
// detail when err is a refusal.
func refusalBody(err error) map[string]string {
	text := storedErrorText(err.Error())
	body := map[string]string{"error": text}
	var se *shapedError
	if errors.As(err, &se) {
		body["what"], body["why"], body["todo"], body["detail"] = se.what, se.why, se.todo, text
	}
	return body
}

func refusalSourcelessScan(name string) error {
	return refusal("This archive has no source folder.", "Its files come from the media you adopt.", "Adopt a drive into it instead.",
		fmt.Errorf("%q is a sourceless archive — it has no source folder to scan. Its files come from the media you adopt into it (Adopt a drive…)", name))
}

func refusalSourcelessReconcile(name string) error {
	return refusal("This archive has no source folder.", "There is nothing to compare it against.", "Adopt media into it to add files.",
		fmt.Errorf("%q is a sourceless archive — there is no source folder to reconcile against; its truth is the union of adopted media", name))
}

func refusalDriveGone() error {
	return refusal("That drive is not plugged in any more.", "The plan needs its size.", "Refresh the list and choose it again.",
		fmt.Errorf("that drive is not plugged in any more: refresh the list and choose it again"))
}

func refusalCannotPlan(drive, reason string) error {
	return refusal("Obelisk cannot plan for that drive.", "Its size could not be used.", "Choose another medium or a custom size.",
		fmt.Errorf("cannot plan for %s: %s; choose another medium or a custom size", drive, reason))
}

// refusalSpannedBurn refuses to burn packages split into parts. Planning them again
// makes nothing, as their files are already packaged, so the advice is to write them.
func refusalSpannedBurn(names ...string) error {
	what, it := "Package "+names[0]+" can't be burned to a disc yet.", "It is one file split into parts"
	if len(names) > 1 {
		what, it = "These packages can't be burned to a disc yet: "+strings.Join(names, ", ")+".", "Each is one file split into parts"
	}
	return refusal(what, it+", and a burn would not count as a copy.",
		"Write to drives or tapes with Write next segment on Packages. For a disc, a file this size has to be planned for a larger disc from the start.",
		fmt.Errorf("package %s: one file split into parts can't be burned yet; write it to drives or tapes with Write next segment", strings.Join(names, ", ")))
}

func refusalVolumeExists(label string) error {
	label = strings.TrimSpace(label)
	return refusal("A volume with that name already exists.", "Two volumes cannot share a name.", "Choose it from the list, or use another name.",
		fmt.Errorf("a volume named %q already exists: choose it from the list, or use another name", label))
}

func refusalNoDevice(mount string) error {
	return refusal("Obelisk could not read this drive's serial and model.", "Docks and USB bridges can hide them; nothing was changed.", "Try a direct connection, or go on without it.",
		fmt.Errorf("could not resolve a physical device for %s (external docks/USB bridges can mask this; nothing changed)", mount))
}

func refusalDriveKeyUnconfirmed() error {
	return refusal("The drive key was not changed.", "Changing it can make tapes unreadable.", "Confirm the change, then send it again.",
		fmt.Errorf("refusing to change the drive key without explicit confirmation (confirm:true)"))
}

func refusalNeedsConfirmation(op string) error {
	return refusal("This action needs your confirmation.", "It deletes or overwrites things.", "Prepare it, then type the word shown.",
		fmt.Errorf("this action needs confirmation: prepare it with POST /api/destructive/prepare (op %q), then execute it with the typed word", op))
}

func refusalTooManyDownloads() error {
	return refusal("Too many downloads are waiting.", "Each one holds a ticket until it is used.", "Try again shortly.",
		errors.New("too many downloads are waiting; try again shortly"))
}
