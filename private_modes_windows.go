//go:build windows

package main

// Folder rights on Windows are ACLs, not modes; nothing is changed there.
func tightenTopFiles(string) int             { return 0 }
func tightenOwnedTree(string, ...string) int { return 0 }
