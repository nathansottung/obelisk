package main

import (
	"log"
	"sync"
)

// keepawake.go — the PC must not go to sleep while a job runs.
//
// Each job takes a hold when its work starts and drops it, in a defer, when the
// work returns: done, failed, refused or panicked, and whatever its row on the job
// board says by then. The first hold asks the operating system to stay awake and
// the last one dropped withdraws it, so nothing is asked while no job runs. A job
// left RUNNING by an earlier run takes no hold, because no work starts for it.
// Work that is not a job takes none either.
//
// On Windows this is a power request (keepawake_windows.go); elsewhere nothing is
// done (keepawake_other.go). The system only is held, not the display.

// keepAwake counts the jobs at work. Its zero value is ready to use.
type keepAwake struct {
	// ask is a test seam: nil means the operating system (platformKeepAwake).
	ask func(reason string) (release func() error, err error)

	mu      sync.Mutex
	jobs    int
	release func() error // withdraws the request; nil when none was made
	logged  bool         // a failure has been logged
}

// hold keeps the computer awake until the returned function is called. It never
// fails: a request the system refuses is logged once and the job goes on.
func (k *keepAwake) hold() (release func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.jobs++
	if k.jobs == 1 {
		ask := k.ask
		if ask == nil {
			ask = platformKeepAwake
		}
		rel, err := ask("Obelisk is running a job")
		k.failed(err)
		k.release = rel
	}
	return sync.OnceFunc(k.drop)
}

func (k *keepAwake) drop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.jobs--
	if k.jobs == 0 && k.release != nil {
		k.failed(k.release())
		k.release = nil
	}
}

// failed logs the first failure to hold or release. Caller holds k.mu.
func (k *keepAwake) failed(err error) {
	if err == nil || k.logged {
		return
	}
	k.logged = true
	log.Printf("keeping the computer awake during jobs: %v", err)
}
