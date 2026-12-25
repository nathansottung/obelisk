//go:build !windows

package main

// platformKeepAwake does nothing: Obelisk holds sleep off only on Windows.
func platformKeepAwake(string) (func() error, error) { return nil, nil }
