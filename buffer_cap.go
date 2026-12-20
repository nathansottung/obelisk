package main

import "fmt"

// A write's RAM buffer never takes more than this share of the memory that is
// free when the write starts, whatever the setting or the request says.
const bufferFreeShare = 0.5

// bufferUnknownGB is the buffer used on a machine whose free memory cannot be read.
const bufferUnknownGB = 1.0

// memoryNow reads the machine's memory. A variable so tests can stand in for it.
var memoryNow = SystemMemory

// bufferCapGB is the most RAM, in GB, a write buffer may use now. known is false
// when free memory could not be read and the small safe value is returned.
func bufferCapGB() (gb float64, known bool) {
	m := memoryNow()
	if m.AvailableBytes <= 0 {
		return bufferUnknownGB, false
	}
	return float64(m.AvailableBytes) * bufferFreeShare / 1e9, true
}

// capBuffer returns the buffer to use for a requested size and, when it had to
// be made smaller, a few words saying so. It only sizes the in-memory buffer:
// what is written, hashed and verified does not depend on it.
func capBuffer(wantGB float64) (float64, string) {
	limit, known := bufferCapGB()
	if wantGB <= limit {
		return wantGB, ""
	}
	if !known {
		return limit, fmt.Sprintf("memory buffer %.1f GB instead of %.1f GB: free memory could not be read", limit, wantGB)
	}
	return limit, fmt.Sprintf("memory buffer %.1f GB instead of %.1f GB: that is the safe share of the free memory", limit, wantGB)
}
