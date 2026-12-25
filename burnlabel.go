package main

// burnlabel.go — the label a burned disc is given ({LABEL} in burn_command).

import (
	"regexp"
	"strings"
)

// discLabelMax is the longest label xorriso takes.
const discLabelMax = 32

// plainLabel is a name both burners take as it is: up to 32 printable ASCII
// characters. UDF and Joliet hold fewer of anything else.
var plainLabel = regexp.MustCompile(`^[ -~]{1,32}$`).MatchString
var notLabelChars = regexp.MustCompile(`[^A-Z0-9]+`)

// discLabel is the disc label of a package, the same every time. A name of up to
// 32 printable ASCII characters is used as it is. Any other becomes a readable
// start, the package number and a short hash of the whole name (A-Z, 0-9 and _),
// so long names that begin alike still get different labels. Files on the disc
// keep their full names. Windows may show only the first 16 characters of a
// label on a Joliet disc; the Burn page shows the whole label.
func discLabel(name string) string {
	if plainLabel(name) {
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
