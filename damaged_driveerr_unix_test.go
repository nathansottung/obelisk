//go:build !guionly && unix

package main

import "syscall"

// sampleDriveErr is what this system reports when the drive cannot read (EIO).
var sampleDriveErr error = syscall.EIO
