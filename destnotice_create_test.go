package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// The window that offers to create a folder is a question, not an error: no ✗ line,
// the folder named once, and a short button.
func TestDestCreateNotice_IsAQuestionNamingTheFolderOnce(t *testing.T) {
	in := &destInspection{
		intended:    `C:\data\backups\new`,
		anchorCanon: `C:\data`,
		missing:     []string{"backups", "new"},
	}
	n := destCreateNotice(in)
	if strings.Contains(n.Text, "✗") {
		t.Errorf("a new folder is not an error, but the notice has a ✗:\n%s", n.Text)
	}
	if got := strings.Count(n.Text, in.intended); got != 1 {
		t.Errorf("the folder is named %d times, want once:\n%s", got, n.Text)
	}
	if strings.Contains(n.Title, in.intended) {
		t.Errorf("the title repeats the folder: %q", n.Title)
	}
	var create string
	for _, c := range n.Choices {
		if c.ID == destChoiceCreate {
			create = c.Label
		}
	}
	if create != "Create folder" {
		t.Errorf("the button reads %q, want %q", create, "Create folder")
	}
}

func TestCheckStagingExists_SaysPlainlyWhenMissing(t *testing.T) {
	err := checkStagingExists(filepath.Join(t.TempDir(), "gone"))
	if err == nil || !strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), "Create this folder") || strings.Contains(err.Error(), "GetFileAttributes") {
		t.Fatalf("a missing staging folder gave %v", err)
	}
	if err := checkStagingExists(t.TempDir()); err != nil {
		t.Fatalf("an existing folder was refused: %v", err)
	}
}

func TestDestCreateNotice_OneParentIsSingular(t *testing.T) {
	in := &destInspection{intended: `C:\a\b\c`, anchorCanon: `C:\a`, missing: []string{"b", "c"}}
	if n := destCreateNotice(in); strings.Contains(n.Text, "the 1 folders") {
		t.Errorf("plural for one folder:\n%s", n.Text)
	}
}
