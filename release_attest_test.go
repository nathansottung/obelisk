//go:build !guionly

package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// release_attest_test.go: every published release file carries a build attestation,
// so anyone can check with `gh attestation verify` that a zip, the source archive or
// the image was built by this repository's release workflow from the tagged commit.

// releaseJob returns the text of one job in release.yml, from its key to the next job.
func releaseJob(t *testing.T, wf, name string) string {
	t.Helper()
	i := strings.Index(wf, "\n  "+name+":\n")
	if i < 0 {
		t.Fatalf("release.yml has no %s job", name)
	}
	body := wf[i+1:]
	if k := regexp.MustCompile(`\n  [a-z][a-z-]*:\n`).FindStringIndex(body[1:]); k != nil {
		body = body[:k[0]+1]
	}
	return body
}

func TestRelease_FilesAndImageAreAttested(t *testing.T) {
	b, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	wf := strings.ReplaceAll(string(b), "\r\n", "\n")
	pinned := regexp.MustCompile(`uses: actions/attest-build-provenance@[0-9a-f]{40} # v\d+`)

	rel := releaseJob(t, wf, "release")
	for _, want := range []string{"id-token: write", "attestations: write"} {
		if !strings.Contains(rel, want) {
			t.Errorf("the release job lacks the permission %q that an attestation needs", want)
		}
	}
	if !pinned.MatchString(rel) {
		t.Error("the release job does not attest its files with attest-build-provenance pinned to a commit")
	}
	// SHA-256SUMS.txt lists every zip and the source archive, so attesting by it
	// covers each published file; it must be written before the attestation runs.
	sums, att := strings.Index(rel, "sha256sum *.zip *.tar.gz > SHA-256SUMS.txt"), strings.Index(rel, "subject-checksums: dist/SHA-256SUMS.txt")
	if att < 0 {
		t.Error("the release attestation does not cover the files listed in SHA-256SUMS.txt")
	} else if sums < 0 || sums > att {
		t.Error("the release attestation runs before SHA-256SUMS.txt is written")
	}
	if pub := strings.Index(rel, "Create GitHub Release"); att >= 0 && (pub < 0 || pub < att) {
		t.Error("the release is published before its files are attested")
	}

	img := releaseJob(t, wf, "image")
	for _, want := range []string{"id-token: write", "attestations: write", "packages: write"} {
		if !strings.Contains(img, want) {
			t.Errorf("the image job lacks the permission %q", want)
		}
	}
	if !pinned.MatchString(img) {
		t.Error("the image job does not attest the image with attest-build-provenance pinned to a commit")
	}
	for _, want := range []string{
		"subject-name: ghcr.io/${{ github.repository }}",
		"subject-digest: ${{ steps.push.outputs.digest }}",
		"push-to-registry: true",
	} {
		if !strings.Contains(img, want) {
			t.Errorf("the image attestation lacks %q", want)
		}
	}
	// An attest step that may fail quietly, or not run, guards nothing.
	for job, body := range map[string]string{"release": rel, "image": img} {
		for _, step := range strings.Split(body, "\n      - ")[1:] {
			if !strings.Contains(step, "attest-build-provenance") {
				continue
			}
			if strings.Contains(step, "continue-on-error") || regexp.MustCompile(`(?m)^\s+if:`).MatchString(step) {
				t.Errorf("the %s job's attest step may be skipped or fail quietly", job)
			}
			for _, line := range strings.Split(step, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "#") && strings.Contains(line, "subject-") {
					t.Errorf("the %s job's attest step has its subject commented out", job)
				}
			}
		}
	}
	for _, perm := range regexp.MustCompile(`(?m)^\s*#\s*(id-token|attestations): write`).FindAllString(wf, -1) {
		t.Errorf("a permission is commented out: %q", strings.TrimSpace(perm))
	}
	if !strings.Contains(img, "id: push") {
		t.Error("the image build step has no id: push, so its digest cannot be attested")
	}
}

// The notes for this release say how to check an attestation.
func TestRelease_NotesSayHowToCheckAttestations(t *testing.T) {
	b, err := os.ReadFile("RELEASE-NOTES-0.9.2.md")
	if err != nil {
		t.Fatal(err)
	}
	notes := string(b)
	for _, want := range []string{
		"gh attestation verify obelisk-windows-amd64.zip -R nathansottung/obelisk",
		"gh attestation verify oci://ghcr.io/nathansottung/obelisk:",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("the release notes do not show %q", want)
		}
	}
	if strings.Contains(notes, "is added here when signing lands") {
		t.Error("the release notes still say signatures are not there yet")
	}
}
