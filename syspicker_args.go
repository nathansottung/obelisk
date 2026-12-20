//go:build !guionly

package main

// syspicker_args.go — the fixed argument lists for the dialog programs on macOS and
// Linux (syspicker_unix.go). They build on every system so a test can check them.
// A start folder is always its own argument or a script argument, never script text.

import "strings"

func osascriptArgs(file bool, start string) []string {
	what := "folder"
	if file {
		what = "file"
	}
	if start == "" {
		return []string{"-e", `POSIX path of (choose ` + what + ` with prompt "Choose a ` + what + `")`}
	}
	// The folder arrives as argv, not as script text.
	return []string{
		"-e", "on run argv",
		"-e", `return POSIX path of (choose ` + what + ` with prompt "Choose a ` + what + `" default location (POSIX file (item 1 of argv)))`,
		"-e", "end run",
		start,
	}
}

func zenityArgs(file bool, start string) []string {
	args := []string{"--file-selection"}
	title := "Choose a file"
	if !file {
		args = append(args, "--directory")
		title = "Choose a folder"
	}
	args = append(args, "--title="+title)
	if start != "" {
		args = append(args, "--filename="+strings.TrimRight(start, "/")+"/")
	}
	return args
}

func kdialogArgs(file bool, start string) []string {
	title := "Choose a file"
	verb := "--getopenfilename"
	if !file {
		title = "Choose a folder"
		verb = "--getexistingdirectory"
	}
	args := []string{"--title", title, verb}
	if start != "" {
		args = append(args, start) // absolute, so it starts with "/"
	}
	return args
}
