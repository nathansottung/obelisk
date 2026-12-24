package main

// burn_disc.go — what happens to a disc after the burner is done with it: waiting
// for the drive to load it again, reading it back, and checking it later.

import (
	"errors"
	"time"
)

// burnDiscWaitFor is how long a burn waits for its disc to be readable again, and
// burnCheckWaitFor how long Check this disc does. Variables so tests can set them.
var (
	burnDiscWaitFor  = 5 * time.Minute
	burnCheckWaitFor = 30 * time.Second
)

// burnDiscPause waits between two looks at the drive; stop ends it early. A variable
// so a test can change what the drive shows, without sleeping.
var burnDiscPause = func(stop <-chan struct{}) {
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case <-stop:
	case <-t.C:
	}
}

// BurnDiscView is a queued disc with what it came to.
type BurnDiscView struct {
	BurnDisc
	Result   string `json:"result"`
	CanCheck bool   `json:"can_check"`
}

// BurnQueueView is a burn queue with its counts.
type BurnQueueView struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	MediaKind string         `json:"media_kind"`
	CreatedAt time.Time      `json:"created_at"`
	AllDone   bool           `json:"all_done"`
	Waiting   int            `json:"waiting_to_read"`
	Failed    int            `json:"failed"`
	Discs     []BurnDiscView `json:"discs"`
}

var errBurnNotBuilt = errors.New("not built yet")

func (a *App) BurnQueueViews() []BurnQueueView { return nil }

func (a *App) CheckBurnDisc(queueID, chunkID int, bv BurnVolume, progress func(float64, string)) (map[string]any, error) {
	return nil, errBurnNotBuilt
}

func (a *App) BurnDiscAgain(queueID, chunkID int) error { return errBurnNotBuilt }

func (a *App) StopBurnWait(queueID int) bool { return false }
