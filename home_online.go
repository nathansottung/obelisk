package main

// home_online.go — the connected-drive lookup behind Home. It can shell out once per
// drive, so Home never waits for it: /api/home answers with "pending" and the page asks
// /api/home/online afterwards.

import (
	"strings"
	"sync"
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

// onlineProbe caches the lookup briefly: the dashboard must not repeat it on every load.
// run is held while a lookup runs, so only one runs at a time.
var onlineProbe struct {
	mu  sync.Mutex
	run sync.Mutex
	at  time.Time
	val *onlineResult
}

// onlineProbeTimeout bounds one lookup, so one that hangs cannot block later ones.
var onlineProbeTimeout = 20 * time.Second

// The system calls behind the lookup; tests replace them.
var (
	homeMounts   = func() []MountInfo { return enumerateMounts() }
	homeIdentity = func(path string) (DeviceIdentity, error) { return resolveDeviceIdentity(path) }
)

// probeOnlineVolumes is the real lookup; tests replace it.
var probeOnlineVolumes = func(a *App) onlineResult { return a.lookupOnlineVolumes() }

func (a *App) onlineVolumeIDsCached() map[int]bool { return a.onlineResultCached().IDs }

func (a *App) onlineResultCached() onlineResult {
	if r, ok := onlineFresh(); ok {
		return r
	}
	onlineProbe.run.Lock()
	defer onlineProbe.run.Unlock()
	if r, ok := onlineFresh(); ok {
		return r
	}
	done := make(chan onlineResult, 1)
	go func() { done <- probeOnlineVolumes(a) }()
	var r onlineResult
	select {
	case r = <-done:
	case <-time.After(onlineProbeTimeout):
		r = onlineResult{IDs: map[int]bool{}, TimedOut: true}
	}
	onlineProbe.mu.Lock()
	onlineProbe.val, onlineProbe.at = &r, time.Now()
	onlineProbe.mu.Unlock()
	return r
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
	out := onlineResult{IDs: map[int]bool{}}
	if len(a.Store.Volumes()) == 0 {
		return out // nothing registered: skip the per-drive lookup
	}
	for _, m := range homeMounts() {
		id, err := homeIdentity(m.Path)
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
