//go:build !windows && !unix

package main

func isDriveReadError(error) bool { return false }
