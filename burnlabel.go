package main

// burnlabel.go — the label a burned disc is given ({LABEL} in burn_command).

import (
	"regexp"
	"strings"
)

// discLabelMax is how much of a label Windows shows: a Joliet volume name holds
// 16 characters, though other disc file systems allow 32.
const discLabelMax = 16

var validDiscLabel = regexp.MustCompile(`^[A-Z0-9_]{1,16}$`).MatchString
var notLabelChars = regexp.MustCompile(`[^A-Z0-9]+`)

// discLabel is the disc label of a package: at most 16 of A-Z, 0-9 and _, the
// same every time. A name that already is one stays. Any other is a readable
// start, the package number, and a short hash of the whole name, so long names
// that begin alike still get different labels. Files on the disc keep their
// full names.
func discLabel(name string) string {
	if validDiscLabel(name) {
		return name
	}
	hash := strings.ToUpper(sha256Hex([]byte(name))[:6])
	room := discLabelMax - len(hash) - 1
	readable := strings.Trim(notLabelChars.ReplaceAllString(strings.ToUpper(name), "_"), "_")
	if len(readable) > room {
		tail := readable[strings.LastIndexByte(readable, '_')+1:]
		if n := room - len(tail) - 1; n > 0 && len(tail) < len(readable) {
			readable = strings.TrimRight(readable[:n], "_") + "_" + tail
		} else {
			readable = readable[:room]
		}
	}
	if readable = strings.Trim(readable, "_"); readable == "" {
		return hash
	}
	return readable + "_" + hash
}
