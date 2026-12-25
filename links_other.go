//go:build !windows

package main

import "errors"

// reparseTag: only Windows has reparse points. An irregular file elsewhere stays
// unsupported.
func reparseTag(string) (uint32, error) {
	return 0, errors.New("not a regular file")
}
