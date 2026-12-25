//go:build !guionly

package main

// rc1_b5_test.go: disc names and sizes on Windows.

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var discLabelShape = regexp.MustCompile(`^[A-Z0-9_]+$`).MatchString

func TestB5DiscLabel(t *testing.T) {
	long := "A-Very-Long-Archive-Name"
	names := []string{long + "-c0001", long + "-c0002", long + "-inc0001", long + "-inc0002",
		"A-2-c0001", "A_2-c0001", "MIRROR-" + long + "-V1-root-aaaaaa", "MIRROR-" + long + "-V1-root-bbbbbb"}
	seen := map[string]string{}
	for _, n := range names {
		l := discLabel(n)
		// 16 is what Windows shows of a Joliet disc.
		if len(l) > 16 || !discLabelShape(l) {
			t.Errorf("label %q of %q is not up to 16 of A-Z 0-9 _", l, n)
		}
		if l != discLabel(n) {
			t.Errorf("label of %q changes between calls", n)
		}
		if seen[l] != "" {
			t.Errorf("%q and %q share the label %q", seen[l], n, l)
		}
		seen[l] = n
	}
	if l := discLabel("DISC_01"); l != "DISC_01" {
		t.Errorf("a short valid name became %q", l)
	}
	if l := discLabel(long + "-c0001"); !strings.Contains(l, "C0001") {
		t.Errorf("label %q lost the package number", l)
	}
}

func TestB5SuggestedCommandPerPlatform(t *testing.T) {
	prev := burnGOOS
	t.Cleanup(func() { burnGOOS = prev })
	for goos, prog := range map[string]string{"windows": "ImgBurn.exe", "linux": "xorriso", "darwin": "xorriso"} {
		burnGOOS = goos
		cmd := suggestedBurnCommand()
		argv, err := burnArgv(cmd, `C:\stage dir\PKG`, "PKG_1")
		if err != nil {
			t.Fatalf("%s: suggested command refused: %v", goos, err)
		}
		if got := burnProgramName(argv[0]); got != prog {
			t.Errorf("%s: suggests %q, want %s", goos, got, prog)
		}
		if note := burnCommandNote(cmd); note != "" {
			t.Errorf("%s: the suggested command is warned about: %s", goos, note)
		}
		at := func(a string) int { return slices.Index(argv, a) }
		if prog == "xorriso" {
			if i := at("-joliet"); i < 0 || argv[i+1] != "on" || i > at("-map") {
				t.Errorf("%s: no -joliet on before -map: %q", goos, argv)
			}
		} else if i := at("/FILESYSTEM"); i < 0 || argv[i+1] != "UDF" {
			t.Errorf("%s: no /FILESYSTEM UDF: %q", goos, argv)
		}
		resp := configResponse(Config{}, nil)
		if resp["burn_suggestion"] != cmd {
			t.Errorf("%s: the config answer suggests %v", goos, resp["burn_suggestion"])
		}
	}
}

func TestB5OldSavedCommandIsNotedNotChanged(t *testing.T) {
	for _, old := range []string{
		`xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -map "{SRC}" / -commit`,
		`"C:\Program Files (x86)\ImgBurn\ImgBurn.exe" /MODE BUILD /BUILDOUTPUTMODE DEVICE /BUILDINPUTMODE STANDARD /DEST E: /SRC "{SRC}" /VOLUMELABEL "{LABEL}" /START /CLOSESUCCESS /NOIMAGEDETAILS`,
	} {
		resp := configResponse(Config{BurnCommand: old}, nil)
		if note, _ := resp["burn_note"].(string); note == "" {
			t.Errorf("no note for %s", old)
		}
		if resp["config"].(Config).BurnCommand != old {
			t.Errorf("the saved command was changed: %s", old)
		}
	}
	for _, ok := range []string{"", "not a command (", `growisofs -Z /dev/sr0 -R -J -udf -V "{LABEL}" "{SRC}"`} {
		if note := burnCommandNote(ok); note != "" {
			t.Errorf("%q noted: %s", ok, note)
		}
	}
}

// The commands in the documents are the ones Obelisk suggests.
func TestB5DocumentedCommandsMatch(t *testing.T) {
	for file, cmds := range map[string][]string{
		"README.md":                             {xorrisoBurnCommand, imgburnBurnCommand},
		"docs/handbook/06-discs-and-drives.md": {xorrisoBurnCommand, imgburnBurnCommand},
		"docs/INTERNAL-TEST.md":                 {imgburnBurnCommand},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// INTERNAL-TEST names the tester's own drive letter.
		text := strings.ReplaceAll(string(b), "/DEST Y:", "/DEST E:")
		for _, c := range cmds {
			if !strings.Contains(text, c) {
				t.Errorf("%s does not give the suggested command %s", file, c)
			}
		}
	}
}
