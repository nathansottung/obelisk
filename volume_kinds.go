package main

import "strings"

// volumeKindNames maps the names shown in the kind lists, and the stored values in
// any case, to the one stored value. A kind not listed here is kept as it was typed.
var volumeKindNames = map[string]string{
	"hdd": "HDD", "hard drive": "HDD", "ssd": "SSD",
	"flash": "FLASH", "flash drive": "FLASH",
	"tape": "TAPE", "optical": "OPTICAL", "disc": "OPTICAL", "other": "OTHER",
}

// normalizeKind returns the stored value for a kind name: "Flash drive", "flash"
// and "FLASH" all become FLASH. Anything it does not know (a kind from a newer
// Obelisk, or typed by hand) is kept, trimmed.
func normalizeKind(k string) string {
	k = strings.TrimSpace(k)
	if v, ok := volumeKindNames[strings.ToLower(k)]; ok {
		return v
	}
	return k
}

func normalizeKinds(ks []string) []string {
	out := make([]string, 0, len(ks))
	for _, k := range ks {
		out = append(out, normalizeKind(k))
	}
	return out
}

// isUnknownKind says a volume's kind is not known: OTHER, or none. Such drives do
// not count as a kind of media of their own.
func isUnknownKind(k string) bool {
	k = normalizeKind(k)
	return k == "" || k == "OTHER"
}

// validVolumeKind returns the stored value for a kind a person may set, or false.
func validVolumeKind(k string) (string, bool) {
	switch n := normalizeKind(k); n {
	case "HDD", "SSD", "FLASH", "TAPE", "OPTICAL", "OTHER":
		return n, true
	}
	return "", false
}
