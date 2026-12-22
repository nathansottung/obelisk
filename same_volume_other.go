//go:build !windows && !linux

package main

// onNetworkMount cannot tell on this system without touching the path, so it says
// no; the 3 s limit is the only protection against a share that does not answer.
func onNetworkMount(string) bool { return false }
