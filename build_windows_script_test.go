package main

// build_windows_script_test.go — the Windows package build (scripts/build-windows.ps1)
// and its start shortcut. Nothing here builds Obelisk: the version rules run through the
// script's -PrintVersion switch, in a throwaway git repository.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	buildScriptPath = "scripts/build-windows.ps1"
	startCmdPath    = "scripts/windows/Start Obelisk.cmd"
)

func TestWindowsPackage_FilesAreThere(t *testing.T) {
	script, err := os.ReadFile(buildScriptPath)
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range script {
		if b > 127 { // Windows PowerShell 5.1 reads a file with no byte-order mark as the system code page
			t.Fatalf("%s: byte %d is not ASCII", buildScriptPath, i)
		}
	}
	cmd, err := os.ReadFile(startCmdPath)
	if err != nil {
		t.Fatal(err)
	}
	// cmd.exe can misread a batch file with bare LF line ends: the file is kept byte-exact.
	if bytes.Count(cmd, []byte("\n")) != bytes.Count(cmd, []byte("\r\n")) {
		t.Errorf("%s must use CRLF line ends only", startCmdPath)
	}
	// Obelisk opens the browser itself; a second window from the shortcut would be a second sign-in.
	if bytes.Contains(bytes.ToLower(cmd), []byte("start ")) && bytes.Contains(bytes.ToLower(cmd), []byte("http")) {
		t.Errorf("%s opens a browser; Obelisk does that itself", startCmdPath)
	}
	if !bytes.Contains(cmd, []byte(`%~dp0`)) {
		t.Errorf("%s must start the program from its own folder", startCmdPath)
	}
	if _, err := os.Stat("docs/INTERNAL-TEST.md"); err != nil {
		t.Error(err)
	}
	ignore, err := os.ReadFile(".gitignore")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(string(ignore), "\r", ""), "\ndist/\n") {
		t.Error(".gitignore must ignore dist/")
	}
}

// The release workflow and the local script put the same files in a Windows zip.
func TestWindowsPackage_ReleaseZipHoldsTheSameFiles(t *testing.T) {
	yml, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	// Only the lines of the zip step count: the names must be copied into the staged folder
	// that is zipped, not just mentioned somewhere in the file.
	var step []string
	for _, line := range strings.Split(strings.ReplaceAll(string(yml), "\r", ""), "\n") {
		if strings.Contains(line, `cp `) && strings.Contains(line, `"$stage/"`) {
			step = append(step, line)
		}
	}
	text := strings.Join(step, "\n")
	if !strings.Contains(string(yml), `zip -q -r "../../dist/obelisk-${goos}-${goarch}.zip" .`) {
		t.Error("release.yml no longer zips the staged folder")
	}
	for _, want := range []string{"docs/INTERNAL-TEST.md", "docs/RESTORE_RUNBOOK.md", "scripts/windows/Start Obelisk.cmd"} {
		if !strings.Contains(text, want) {
			t.Errorf("the zip step of release.yml does not copy %s into the staged folder", want)
		}
	}
	script, err := os.ReadFile(buildScriptPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"INTERNAL-TEST.md", "RESTORE_RUNBOOK.md", "Start Obelisk.cmd", "README.md", "LICENSE", "SHA-256SUMS.txt"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("%s does not stage %s", buildScriptPath, want)
		}
	}
}

// runBuildScript runs the script from a throwaway repository and returns what it printed.
func runBuildScript(t *testing.T, repo string, args ...string) (string, error) {
	t.Helper()
	argv := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-File", filepath.Join(repo, "scripts", "build-windows.ps1")}, args...)
	c := exec.Command("powershell.exe", argv...)
	c.Dir = repo
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	return strings.TrimSpace(out.String()), err
}

func TestWindowsPackage_VersionStamp(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the build script is for Windows PowerShell")
	}
	if _, err := exec.LookPath("powershell.exe"); err != nil {
		t.Skip("no powershell.exe")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	script, err := os.ReadFile(buildScriptPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "scripts", "build-windows.ps1"), script, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The identity comes from the environment: no git setting is changed.
	env := append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_COMMITTER_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_EMAIL=test@example.invalid")
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
		c.Dir, c.Env = repo, env
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "first")
	short := git("rev-parse", "--short", "HEAD")

	// No tag: git describe gives the short commit, which is not added twice.
	if out, err := runBuildScript(t, repo, "-PrintVersion"); err != nil || out != short {
		t.Fatalf("untagged: got %q, %v; want %q", out, err, short)
	}
	// A tag on the commit does not name the commit, so it is added.
	git("tag", "v1.2.3")
	if out, err := runBuildScript(t, repo, "-PrintVersion"); err != nil || out != "v1.2.3+"+short {
		t.Fatalf("tagged: got %q, %v; want %q", out, err, "v1.2.3+"+short)
	}
	// -Version wins over the tag, and gets the commit too.
	if out, err := runBuildScript(t, repo, "-PrintVersion", "-Version", "v2.0.0-rc1"); err != nil || out != "v2.0.0-rc1+"+short {
		t.Fatalf("-Version: got %q, %v", out, err)
	}
	// A version that already holds the commit is left as it is.
	named := "v2.0.0-g" + strings.ToUpper(short)
	if out, err := runBuildScript(t, repo, "-PrintVersion", "-Version", named); err != nil || out != named {
		t.Fatalf("commit already in the version: got %q, %v; want %q", out, err, named)
	}
	// A version that cannot be part of a file name is refused.
	if out, err := runBuildScript(t, repo, "-PrintVersion", "-Version", "v1 2"); err == nil {
		t.Fatalf("a version with a space was accepted: %q", out)
	}
	// An uncommitted change to a tracked file: refused, unless allowed; then -dirty comes last.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runBuildScript(t, repo, "-PrintVersion"); err == nil || !strings.Contains(out, "uncommitted") {
		t.Fatalf("dirty tree: got %q, %v; want a refusal that says so", out, err)
	}
	if out, err := runBuildScript(t, repo, "-PrintVersion", "-AllowDirty"); err != nil || out != "v1.2.3+"+short+"-dirty" {
		t.Fatalf("dirty, allowed: got %q, %v; want %q", out, err, "v1.2.3+"+short+"-dirty")
	}
	// A new file that is not ignored goes into the build (go build compiles untracked
	// .go files and embeds untracked files), so it counts as a change.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "scratch.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runBuildScript(t, repo, "-PrintVersion"); err == nil || !strings.Contains(out, "uncommitted") {
		t.Fatalf("untracked file: got %q, %v; want a refusal that says so", out, err)
	}
}
