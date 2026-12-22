//go:build !guionly

package main

// docs_paths_test.go: tracked text files must not carry a real person's home folder.

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

var homePathRE = regexp.MustCompile(`(?i)(?:\b[A-Z]:[\\/]+Users[\\/]+|/Users/|/home/)([A-Za-z0-9_-]+)`)

// placeholderHomeNames are names that stand for "any user" or belong to CI.
var placeholderHomeNames = map[string]bool{
	"you": true, "user": true, "username": true, "name": true, "me": true,
	"runneradmin": true, "runner": true, "example": true, "public": true,
	"default": true, "shared": true, "x": true, "foo": true, "alice": true, "bob": true,
	"a": true, "b": true, "u": true, "data": true, "online": true,
}

func TestDocs_NoPersonalHomePaths(t *testing.T) {
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("git ls-files unavailable: %v", err)
	}
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" || strings.HasPrefix(name, "testdata/") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			continue // missing, unreadable or binary
		}
		for _, m := range homePathRE.FindAllSubmatch(b, -1) {
			if !placeholderHomeNames[strings.ToLower(string(m[1]))] {
				t.Errorf("%s contains a personal home path %q; use a placeholder such as <you>", name, m[0])
				break
			}
		}
	}
}
