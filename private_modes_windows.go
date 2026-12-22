//go:build windows

package main

import "os"

// privateFileMode stays 0644 on Windows: folder and file rights there are ACLs, not
// modes, and nothing about them is changed.
const privateFileMode os.FileMode = 0o644

func tightenTopFiles(string) int                      { return 0 }
func tightenDataFolder(string, string, ...string) int { return 0 }
