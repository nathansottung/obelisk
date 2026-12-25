//go:build !guionly

package main

// burn_routes.go — what can be done with one disc of a burn queue.

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
)

func burnRoutes(mux routeRegistrar, app *App) {
	// Read a disc that was burned and not read back. An optional volume_id or
	// new_volume is where it is recorded once it reads good.
	mux.HandleFunc("POST /api/burnqueues/{id}/discs/{chunk}/check", func(w http.ResponseWriter, r *http.Request) {
		id, chunk := pathID(r), discChunkID(r)
		q, _, err := app.queuedDisc(id, chunk)
		if err != nil {
			jsonErr(w, 404, err)
			return
		}
		b := body(r)
		bv := BurnVolume{ID: int(f(b, "volume_id"))}
		if nv, ok := b["new_volume"].(map[string]any); ok && s(nv, "label") != "" {
			bv.New = &Volume{Label: s(nv, "label"), Barcode: s(nv, "barcode"), Kind: normalizeKind(s(nv, "kind")), Location: s(nv, "location"), Offsite: bl(nv, "offsite")}
		}
		if err := app.checkBurnVolume(bv); err != nil {
			jsonErr(w, 409, err)
			return
		}
		confirmed := bl(b, "confirm_drive")
		if err := app.checkDiscDrive(id, chunk, bv, confirmed); err != nil {
			driveErr(w, err, nil)
			return
		}
		startedOn(w).write(app.burnJobStarted(id)(runJob(app, "burn", "Check a disc in "+q.Name, func(p func(float64, string)) (map[string]any, error) {
			return app.CheckBurnDisc(id, chunk, bv, p, confirmed)
		})))
	})
	mux.HandleFunc("POST /api/burnqueues/{id}/discs/{chunk}/again", func(w http.ResponseWriter, r *http.Request) {
		if err := app.BurnDiscAgain(pathID(r), discChunkID(r)); err != nil {
			code := 409
			if errors.Is(err, errNoBurnDisc) {
				code = 404
			}
			jsonErr(w, code, err)
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/burnqueues/{id}/stop-waiting", func(w http.ResponseWriter, r *http.Request) {
		if app.Store.BurnQueue(pathID(r)) == nil {
			jsonErr(w, 404, fmt.Errorf("burn queue not found"))
			return
		}
		jsonOut(w, map[string]any{"stopped": app.StopBurnWait(pathID(r))})
	})
}

func discChunkID(r *http.Request) int {
	n, _ := strconv.Atoi(r.PathValue("chunk"))
	return n
}
