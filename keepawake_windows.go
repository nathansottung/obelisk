package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A power request, rather than SetThreadExecutionState: that state belongs to the
// OS thread that set it, and a goroutine moves between threads, so it would need a
// locked goroutine of its own. A request is a handle any thread may use, it names
// its reason in "powercfg /requests", and Windows drops it if the program ends.
var (
	modkernel32awake       = windows.NewLazySystemDLL("kernel32.dll")
	procPowerCreateRequest = modkernel32awake.NewProc("PowerCreateRequest")
	procPowerSetRequest    = modkernel32awake.NewProc("PowerSetRequest")
	procPowerClearRequest  = modkernel32awake.NewProc("PowerClearRequest")
)

// reasonContext is REASON_CONTEXT with a simple reason string.
type reasonContext struct {
	version uint32 // POWER_REQUEST_CONTEXT_VERSION, 0
	flags   uint32
	reason  *uint16
	_       [3]uintptr // room for the union's larger member
}

const (
	powerRequestContextSimpleString = 0x1
	powerRequestSystemRequired      = 1 // the system stays awake; the display may turn off
)

// platformKeepAwake asks Windows not to sleep for lack of use until release is
// called. It needs no administrator rights.
func platformKeepAwake(reason string) (release func() error, err error) {
	for _, p := range []*windows.LazyProc{procPowerCreateRequest, procPowerSetRequest, procPowerClearRequest} {
		if err := p.Find(); err != nil {
			return nil, err
		}
	}
	text, err := windows.UTF16PtrFromString(reason)
	if err != nil {
		return nil, err
	}
	rc := reasonContext{flags: powerRequestContextSimpleString, reason: text}
	h, _, callErr := procPowerCreateRequest.Call(uintptr(unsafe.Pointer(&rc)))
	if windows.Handle(h) == windows.InvalidHandle {
		return nil, fmt.Errorf("PowerCreateRequest: %w", callErr)
	}
	if ok, _, callErr := procPowerSetRequest.Call(h, powerRequestSystemRequired); ok == 0 {
		_ = windows.CloseHandle(windows.Handle(h))
		return nil, fmt.Errorf("PowerSetRequest: %w", callErr)
	}
	return func() error {
		var clearErr error
		if ok, _, callErr := procPowerClearRequest.Call(h, powerRequestSystemRequired); ok == 0 {
			clearErr = fmt.Errorf("PowerClearRequest: %w", callErr)
		}
		return errors.Join(clearErr, windows.CloseHandle(windows.Handle(h)))
	}, nil
}
