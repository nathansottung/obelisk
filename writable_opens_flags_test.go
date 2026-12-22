//go:build !guionly

package main

import "os"

// openWriteBits are the os open flags that make an open write or create, as
// this platform defines them.
func openWriteBits() int {
	return os.O_WRONLY | os.O_RDWR | os.O_APPEND | os.O_CREATE | os.O_TRUNC | os.O_EXCL
}
