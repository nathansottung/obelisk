package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// docs_trial_claims_test.go keeps the README and the handbook to what the code does
// today. It reads the Markdown files as they are in the repository.

func docText(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// userDocs is the README and every handbook page.
func userDocs(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{"README.md": docText(t, "README.md")}
	pages, err := filepath.Glob(filepath.Join("docs", "handbook", "*.md"))
	if err != nil || len(pages) == 0 {
		t.Fatalf("no handbook pages found: %v", err)
	}
	for _, p := range pages {
		out[filepath.ToSlash(p)] = docText(t, filepath.ToSlash(p))
	}
	return out
}

// TestDocs_NoOverclaims: wording that promised more than the program does.
// The exact-phrase checks are deliberate: each phrase is one that was written and
// was untrue, so the test names it. It is a guard against those lines coming back,
// not a review of the prose. "forever" and "perfect" are matched as whole words, so
// "perfectly" in a true sentence (a drive that reads files perfectly) does not trip.
func TestDocs_NoOverclaims(t *testing.T) {
	banned := []string{
		"verifiable forever",
		"every copy is still perfect",
		"You're good",
		"encryption is ON by default",
		"Why interruptions don't matter",
		"nothing to resume",
		"topped up to match your originals",
		"re-verify it on a schedule",
		"It never deletes your data",
		"written perfectly",
		"perfectly-verified",
		"verify it forever",
	}
	whole := regexp.MustCompile(`(?i)\b(forever|perfect)\b`)
	for name, text := range userDocs(t) {
		low := strings.ToLower(text)
		for _, b := range banned {
			if strings.Contains(low, strings.ToLower(b)) {
				t.Errorf("%s still says %q", name, b)
			}
		}
		if m := whole.FindString(strings.ReplaceAll(text, "gone forever", "")); m != "" { // "gone forever" is the true warning about a lost key
			t.Errorf("%s still says %q", name, m)
		}
	}
	// The screens: the About panel and the sidebar tagline must not promise "forever".
	ui := docText(t, "ui/index.html")
	for _, b := range []string{"verify it forever", "on schedule"} {
		if strings.Contains(strings.ToLower(ui), b) {
			t.Errorf("ui/index.html still says %q", b)
		}
	}
}

// TestDocs_NoFastForTrial: the trial guidance must not point at the FAST preset.
func TestDocs_NoFastForTrial(t *testing.T) {
	readme := docText(t, "README.md")
	i := strings.Index(readme, "This build is for testing")
	if i < 0 {
		t.Fatal("README.md has no testing guidance near the top")
	}
	if i > 3000 {
		t.Errorf("the testing guidance starts %d bytes in; it belongs near the top", i)
	}
	guide := readme[i:min(len(readme), i+800)]
	for _, want := range []string{"spare drive", "Leave encryption off", "Most careful (ARCHIVAL)", "restore", "Keep your originals"} {
		if !strings.Contains(guide, want) {
			t.Errorf("testing guidance lacks %q", want)
		}
	}
	if regexp.MustCompile(`(?i)\bfast\b`).MatchString(guide) { // "fastest" is not the FAST preset
		t.Errorf("testing guidance mentions FAST")
	}
}

var mdImage = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)`)

// TestDocs_NoMissingImages: every local image embed points at a file that exists.
func TestDocs_NoMissingImages(t *testing.T) {
	for name, text := range userDocs(t) {
		for _, m := range mdImage.FindAllStringSubmatch(text, -1) {
			ref := m[1]
			if strings.Contains(ref, "://") || strings.HasPrefix(ref, "data:") {
				continue
			}
			ref = strings.SplitN(ref, "#", 2)[0]
			target := filepath.Join(filepath.Dir(filepath.FromSlash(name)), filepath.FromSlash(ref))
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s embeds %s, which does not exist", name, m[1])
			}
		}
	}
}

// TestDocs_HandRestoreUsesACopy: the hand restore works on a copy, never the medium.
func TestDocs_HandRestoreUsesACopy(t *testing.T) {
	for _, rel := range []string{"docs/handbook/08-getting-files-back.md", "docs/RESTORE_RUNBOOK.md"} {
		text := docText(t, rel)
		// Phrases may wrap across lines in the Markdown source.
		flat := strings.Join(strings.Fields(text), " ")
		for _, want := range []string{"Keep the original medium unchanged", "whole package folder", "empty folder", "including those this version writes", "tar -xf"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s lacks %q", rel, want)
			}
		}
		if !strings.Contains(flat, "Work only on that copy") && !strings.Contains(flat, "on that copy only") {
			t.Errorf("%s never says to work only on the copy", rel)
		}
		// Every tar extraction line must point at a folder with -C.
		for _, line := range strings.Split(text, "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(l, "tar -xf ") && !strings.Contains(l, " -C ") {
				t.Errorf("%s has a tar command without -C: %q", rel, l)
			}
		}
	}
}

// TestDocs_WeeklyBackupRescansFirst: step 1 is a rescan, and an interruption is not
// treated as harmless.
func TestDocs_WeeklyBackupRescansFirst(t *testing.T) {
	text := docText(t, "docs/handbook/11-keeping-a-backup-current.md")
	i := strings.Index(text, "1. **Rescan first.**")
	if i < 0 {
		t.Fatal("step 1 does not tell the reader to rescan first")
	}
	if !strings.Contains(text[i:min(len(text), i+400)], "Rescan & compare") {
		t.Error("step 1 does not name Rescan & compare")
	}
	if !strings.Contains(text, "last scan") {
		t.Error("the page does not say the preview uses the last scan")
	}
	if !strings.Contains(text, "rescan the archive and run") {
		t.Error("the page does not say what to do after an interruption")
	}
}

// TestDocs_CheckLevelsMatchTheCode: which levels apply to what, and who starts a check.
func TestDocs_CheckLevelsMatchTheCode(t *testing.T) {
	text := docText(t, "docs/handbook/07-checking-on-your-archive.md")
	for _, want := range []string{
		"always** given a full check",
		"only a full check renews",
		"does not run one on its own",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("handbook 07 lacks %q", want)
		}
	}
	ui := docText(t, "ui/index.html")
	if strings.Contains(ui, "going full on the due date") {
		t.Error("the Balanced preset text promises an automatic full check")
	}
}

// TestDocs_UIWording: the Back up changes preview and the setup destinations.
func TestDocs_UIWording(t *testing.T) {
	ui := docText(t, "ui/index.html")
	if strings.Contains(ui, "Already current — nothing new to back up to this volume.") {
		t.Error("the preview still says \"Already current\"")
	}
	if !strings.Contains(ui, "No files to copy, judged from the last scan.") {
		t.Error("the preview does not say it is judged from the last scan")
	}
	if strings.Contains(ui, "just picks up what's still missing next time") {
		t.Error("the Back up changes dialog still promises an interrupted run picks up where it stopped")
	}
	m := regexp.MustCompile(`const SETUP_Q3=\[([^\]]*)\]`).FindStringSubmatch(ui)
	if m == nil {
		t.Fatal("SETUP_Q3 not found")
	}
	for _, bad := range []string{"'nas'", "'cloud'"} {
		if strings.Contains(m[1], bad) {
			t.Errorf("setup still offers %s as a place to write", bad)
		}
	}
}

// TestDocs_KnownIssuesNamesTheOpenGaps: the edited-file workaround is withdrawn and
// each open gap has an entry.
func TestDocs_KnownIssuesNamesTheOpenGaps(t *testing.T) {
	text := docText(t, "docs/KNOWN_ISSUES.md")
	if strings.Contains(text, "which does copy it") {
		t.Error("KNOWN_ISSUES.md still offers the edited-file workaround")
	}
	// Closed by #128: Back up changes, with Everything not yet on this volume, picks files by path.
	if !strings.Contains(text, "Everything not yet on this volume** now picks files by path") {
		t.Error("KNOWN_ISSUES.md does not list the by-path fix under Fixed on main")
	}
	low := strings.ToLower(text)
	for _, want := range []string{
		"mirror of two folders",
		"renews the check date of the whole mirror",
		"left out of verify",
		"weekly preview uses the last scan",
		"has not been built can be offered as a restore source",
		"cannot restore from a plain mirror",
		"cannot be packaged again unchanged",
		"two partitions of one disk count as two copies",
		"counts as offsite when only some",
	} {
		if !strings.Contains(low, want) {
			t.Errorf("KNOWN_ISSUES.md lacks an entry containing %q", want)
		}
	}
}
