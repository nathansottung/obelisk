//go:build darwin

package main

import "syscall"

// systemMemory reads physical RAM via sysctl (no cgo). Total is hw.memsize (a raw
// 8-byte little-endian value). Available memory is left at zero ("could not be read").
func systemMemory() MemInfo {
	var mi MemInfo
	if raw, err := syscall.Sysctl("hw.memsize"); err == nil {
		// Sysctl returns the value as a string of raw bytes; decode little-endian.
		var v uint64
		for i := 0; i < len(raw) && i < 8; i++ {
			v |= uint64(raw[i]) << (8 * uint(i))
		}
		mi.TotalBytes = int64(v)
	}
	// Free memory is not read here: vm.page_free_count and vm.page_inactive_count could
	// not be confirmed as sysctl names in Apple's documentation or source (the page
	// counters are documented for host_statistics64, not sysctl). With no figure the
	// buffer takes the small safe value instead of a guess.
	return mi
}
