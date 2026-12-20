package main

// syspicker_state.go — the types behind the system folder dialog (syspicker.go).
// They carry no build tag because App (pipeline.go) holds them in every build.

import (
	"context"
	"sync"
	"time"
)

// pickerFacts are the facts the availability rule is made from. Tests inject them.
type pickerFacts struct {
	GOOS            string
	RequestLoopback bool   // the request came from this machine's loopback address, unforwarded
	ListenLoopback  bool   // Obelisk listens on loopback only
	InContainer     bool   // running in a container
	Session         bool   // a desktop session that can show a window
	WSL             bool   // Windows Subsystem for Linux
	Remote          bool   // started from an SSH login
	Tool            string // the dialog program found ("native" on Windows); "" when none
}

// pickerState is the one-dialog-at-a-time gate and the way to stop it.
type pickerState struct {
	mu     sync.Mutex
	busy   bool
	cancel context.CancelFunc
	done   chan struct{}
}

// begin claims the single dialog slot. ctx is cancelled when the request goes away
// or stopPicker runs. It reports false while another dialog is open.
func (p *pickerState) begin(parent context.Context) (ctx context.Context, end func(), ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	p.busy, p.cancel, p.done = true, cancel, done
	return ctx, func() {
		cancel()
		p.mu.Lock()
		p.busy, p.cancel, p.done = false, nil, nil
		p.mu.Unlock()
		close(done)
	}, true
}

// cancelNow tells an open dialog to close and returns at once.
func (p *pickerState) cancelNow() {
	p.mu.Lock()
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// wait returns when the open dialog has ended, or after d.
func (p *pickerState) wait(d time.Duration) {
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(d):
	}
}

// stop cancels an open dialog and waits briefly for it to close.
func (p *pickerState) stop() {
	p.cancelNow()
	p.wait(3 * time.Second)
}
