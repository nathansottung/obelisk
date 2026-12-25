//go:build !windows

package main

import "errors"

// noProgramOpens: only Windows has entries no program can open this way.
func noProgramOpens(error) bool { return false }

// reparseTag: only Windows has reparse points. An irregular file elsewhere stays
// unsupported.
func reparseTag(string) (uint32, error) {
	return 0, errors.New("not a regular file")
}
