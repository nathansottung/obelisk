package main

import "sync"

// keepAwake holds the computer awake while jobs run.
type keepAwake struct {
	mu sync.Mutex
	// ask is a test seam: nil means the operating system (platformKeepAwake).
	ask func(reason string) (release func() error, err error)
}

// hold keeps the computer awake until the returned function is called.
func (k *keepAwake) hold() (release func()) { return func() {} }
