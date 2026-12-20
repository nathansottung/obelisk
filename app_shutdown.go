package main

import "time"

// Shutdown saves what the catalog has pending (a batch's coalesced changes, file
// writes in the database's open transaction) and closes it. The server calls it
// on an interrupt or termination signal. While the first start's catalog upgrade
// runs there is no store yet: the move is safe to stop at any step, and the next
// start finishes it.
func (a *App) Shutdown() error {
	// A system folder dialog that is open is told first, so it is closing while the
	// catalog is saved; then it is waited for, briefly.
	a.picker.cancelNow()
	defer a.picker.wait(2 * time.Second)
	a.swap.mu.Lock()
	s := a.Store
	a.swap.mu.Unlock()
	if s == nil {
		return nil
	}
	return s.Close()
}
