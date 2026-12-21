//go:build !windows

package main

import (
	"fmt"
	"syscall"
	"time"
)

func readVolumeIdentity(path string) (string, bool) {
	p := existingAncestor(path)
	if p == "" {
		return "", false
	}
	return withinTime(3*time.Second, func() (string, bool) {
		var st syscall.Stat_t
		if err := syscall.Stat(p, &st); err != nil {
			return "", false
		}
		return fmt.Sprint(st.Dev), true
	})
}
