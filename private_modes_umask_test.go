//go:build !windows && !guionly

package main

import "syscall"

func umaskForTest(mask int) int { return syscall.Umask(mask) }
