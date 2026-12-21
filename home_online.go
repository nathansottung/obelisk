package main

// home_online.go — the connected-drive lookup behind Home. It can shell out once per
// drive, so Home never waits for it: /api/home answers with "pending" and the page asks
// /api/home/online afterwards.

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// onlineResult is what one lookup found.
type onlineResult struct {
	IDs          map[int]bool
	Unidentified int  // drives whose identity could not be read
	TimedOut     bool // the lookup did not finish in time
}

// Unsure says the connected set may be incomplete.
func (r onlineResult) Unsure() bool { return r.Unidentified > 0 || r.TimedOut }

// homeHooks are the system calls behind the lookup. They sit behind an atomic pointer,
// so a test that replaces them cannot race a lookup that is still running.
type homeHooks struct {
	probe    func(*App) onlineResult
	mounts   func() []MountInfo
	identity func(path string) (DeviceIdentity, error)
}

var hooks atomic.Pointer[homeHooks]

// homeHooksNow gives the hooks in force: the ones a test set, else the real ones. The real
// ones are built on demand (not at start-up) so a build that never serves Home links none
// of the drive calls.
func homeHooksNow() *homeHooks {
	if h := hooks.Load(); h != nil {
		return h
	}
	return &homeHooks{
		probe:    func(a *App) onlineResult { return a.lookupOnlineVolumes() },
		mounts:   func() []MountInfo { return enumerateMounts() },
		identity: func(path string) (DeviceIdentity, error) { return resolveDeviceIdentity(path) },
	}
}

// onlineProbe holds the last answer and the lookup that is running now, if any.
var onlineProbe struct {
	mu       sync.Mutex
	at       time.Time
	val      *onlineResult
	inflight *probeCall
}

type probeCall struct {
	done    chan struct{}
	started time.Time
}

// onlineProbeTimeout is how long one caller waits for a lookup.
// Zero means the default of 20 seconds; tests set it shorter.
var onlineProbeTimeout atomic.Int64

func probeTimeout() time.Duration {
	if d := onlineProbeTimeout.Load(); d > 0 {
		return time.Duration(d)
	}
	return 20 * time.Second
}

func (a *App) onlineVolumeIDsCached() map[int]bool { return a.onlineResultCached().IDs }

// onlineResultCached gives a fresh answer, or starts a lookup and waits for it up to the
// timeout. Only one lookup runs at a time: a caller that finds one running waits for it,
// and when a lookup finishes late its answer is kept for the next caller.
func (a *App) onlineResultCached() onlineResult {
	onlineProbe.mu.Lock()
	if onlineProbe.val != nil && time.Since(onlineProbe.at) < 5*time.Second {
		r := *onlineProbe.val
		onlineProbe.mu.Unlock()
		return r
	}
	call := onlineProbe.inflight
	if call != nil && time.Since(call.started) > probeTimeout() {
		// The running lookup is already over the limit: nobody waits for it again.
		onlineProbe.mu.Unlock()
		return onlineResult{IDs: map[int]bool{}, TimedOut: true}
	}
	if call == nil {
		call = &probeCall{done: make(chan struct{}), started: time.Now()}
		onlineProbe.inflight = call
		probe := homeHooksNow().probe
		go func() {
			r := probe(a)
			if time.Since(call.started) > probeTimeout() {
				r.TimedOut = true // it took too long to be trusted as current
			}
			onlineProbe.mu.Lock()
			onlineProbe.val, onlineProbe.at = &r, time.Now()
			onlineProbe.inflight = nil
			onlineProbe.mu.Unlock()
			close(call.done)
		}()
	}
	onlineProbe.mu.Unlock()
	select {
	case <-call.done:
		onlineProbe.mu.Lock()
		defer onlineProbe.mu.Unlock()
		if onlineProbe.val != nil {
			return *onlineProbe.val
		}
	case <-time.After(probeTimeout()):
	}
	return onlineResult{IDs: map[int]bool{}, TimedOut: true}
}

func onlineFresh() (onlineResult, bool) {
	onlineProbe.mu.Lock()
	defer onlineProbe.mu.Unlock()
	if onlineProbe.val != nil && time.Since(onlineProbe.at) < 5*time.Second {
		return *onlineProbe.val, true
	}
	return onlineResult{}, false
}

// onlineResultIfKnown never looks anything up: it gives the answer when it is fresh, or
// when no volume is registered (nothing to look for), and false otherwise.
func (a *App) onlineResultIfKnown() (onlineResult, bool) {
	if len(a.Store.Volumes()) == 0 {
		return onlineResult{IDs: map[int]bool{}}, true
	}
	return onlineFresh()
}

// homeOnline is the part of Home that needs the drive lookup.
type homeOnline struct {
	VolumesOnline   int  `json:"volumes_online"`
	VolumesSnapshot int  `json:"volumes_snapshot"`
	Unsure          bool `json:"unsure,omitempty"`
}

func (a *App) homeOnlineCounts() homeOnline {
	r := a.onlineResultCached()
	out := homeOnline{VolumesOnline: len(r.IDs), Unsure: r.Unsure()}
	for _, snap := range a.Store.VolumeSnapshots() {
		if !r.IDs[snap.VolumeID] {
			out.VolumesSnapshot++
		}
	}
	return out
}

// lookupOnlineVolumes is the live lookup (never run under test): the registered volumes
// whose drives are connected right now, matched by device serial.
func (a *App) lookupOnlineVolumes() onlineResult {
	h := homeHooksNow()
	out := onlineResult{IDs: map[int]bool{}}
	if len(a.Store.Volumes()) == 0 {
		return out // nothing registered: skip the per-drive lookup
	}
	for _, m := range h.mounts() {
		id, err := h.identity(m.Path)
		if err != nil || (strings.TrimSpace(id.Serial) == "" && id.Partition == "") {
			out.Unidentified++
			continue
		}
		if v := a.Store.VolumeByIdentity(id.Serial, id.Partition); v != nil {
			out.IDs[v.ID] = true
		}
	}
	return out
}
