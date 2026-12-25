package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"buketmatik/internal/app"
	"buketmatik/internal/i18n"
)

// systemRoutes are the web interface's System page: what used to need a
// shell on the receiver. The guard asks for the password for all of them,
// also on the receiver itself, and none takes a name, path or address of
// something to run: what can be installed is fixed in the program.
func (s *server) systemRoutes(mux *http.ServeMux) {
	a := s.app
	mux.HandleFunc("GET /api/system", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.System(r.Context()))
	})
	mux.HandleFunc("GET /api/system/log", func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		lines, next := a.Log(after, 400)
		writeJSON(w, http.StatusOK, map[string]any{"lines": lines, "next": next})
	})
	mux.HandleFunc("GET /api/system/log/download", func(w http.ResponseWriter, r *http.Request) {
		attachment(w, "text/plain; charset=utf-8", "buketmatik", "log")
		io.WriteString(w, a.LogText())
	})
	mux.HandleFunc("GET /api/system/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		attachment(w, "application/zip", "buketmatik-diagnostics", "zip")
		a.Diagnostics(ctx, w)
	})

	mux.HandleFunc("POST /api/system/restart", func(w http.ResponseWriter, r *http.Request) {
		if !a.Restart() {
			reply(w, nil, errNotHere())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true, "restarting": true})
	})
	mux.HandleFunc("POST /api/system/restart-gui", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Force bool `json:"force"`
		}
		if r.ContentLength != 0 && !readJSON(w, r, &body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		via, err := a.RestartGUI(ctx, body.Force)
		switch {
		case errors.Is(err, app.ErrRecording):
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "recording": true})
		case errors.Is(err, app.ErrRestartByHand) && !body.Force && a.CanForceGUIRestart():
			writeJSON(w, http.StatusConflict, map[string]any{"error": i18n.T("The TV cannot be asked whether a recording is running"), "ask": true})
		case err != nil:
			reply(w, nil, err)
		default:
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "via": via})
		}
	})
	mux.HandleFunc("PUT /api/system/port", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Port int `json:"port"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if err := a.SetPort(body.Port); err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "port": body.Port, "restarting": a.Restart()})
	})
	mux.HandleFunc("POST /api/system/tv", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action string `json:"action"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		switch body.Action {
		case "message":
			reply(w, nil, a.Message(ctx, i18n.T("BuketMatik reaches this receiver."), 8))
		case "all-lists":
			reply(w, nil, a.ShowAllLists(ctx))
		case "guide":
			reply(w, nil, a.ImportGuide(ctx))
		default:
			reply(w, nil, app.ErrNotFound)
		}
	})

	mux.HandleFunc("GET /api/system/update", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.UpdateState())
	})
	mux.HandleFunc("POST /api/system/update/check", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.CheckUpdate(r.Context())
		if err != nil {
			reply(w, nil, errors.New(i18n.T("The releases page cannot be reached: %s", v.Error)))
			return
		}
		writeJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("POST /api/system/update", func(w http.ResponseWriter, r *http.Request) {
		if err := a.InstallUpdate(); err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusAccepted, a.UpdateState())
	})

	mux.HandleFunc("GET /api/system/packages", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.Helpers())
	})
	mux.HandleFunc("POST /api/system/packages/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		if err := a.InstallHelper(r.PathValue("id")); err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusAccepted, a.Helpers())
	})

	mux.HandleFunc("GET /api/system/backup", func(w http.ResponseWriter, r *http.Request) {
		attachment(w, "application/zip", "buketmatik-backup", "zip")
		a.WriteBackup(w, true, 1<<30, "")
	})
	mux.HandleFunc("POST /api/system/restore", func(w http.ResponseWriter, r *http.Request) {
		_, err := readForm(w, r, app.MaxBackup, func(_ string, f io.Reader, _ map[string]string) (any, error) {
			return nil, a.Restore(f)
		})
		if err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restarting": a.Restart()})
	})
	mux.HandleFunc("POST /api/system/reset", func(w http.ResponseWriter, r *http.Request) {
		var what app.ResetWhat
		if !readJSON(w, r, &what) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		reply(w, nil, a.Reset(ctx, what))
	})
	mux.HandleFunc("POST /api/system/uninstall", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Purge bool `json:"purge"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if err := a.Uninstall(body.Purge); err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	})
}

func errNotHere() error { return i18n.Error("This works only on a receiver") }

// attachment names a download after the day it was made.
func attachment(w http.ResponseWriter, contentType, name, ext string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.%s"`, name, time.Now().Format("2006-01-02"), ext))
	w.Header().Set("Cache-Control", "no-store")
}

// guideRoutes: which channels have a programme guide, and choosing it by hand.
func (s *server) guideRoutes(mux *http.ServeMux) {
	a := s.app
	mux.HandleFunc("GET /api/epg/channels", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 || limit > 500 {
			limit = 200
		}
		writeJSON(w, http.StatusOK, a.GuideChannels(q.Get("state"), q.Get("q"), max(offset, 0), limit))
	})
	mux.HandleFunc("GET /api/epg/ids", func(w http.ResponseWriter, r *http.Request) {
		ids, err := a.SearchGuideIDs(r.URL.Query().Get("q"), 50)
		if err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": ids})
	})
	mux.HandleFunc("PUT /api/epg/match", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Source string `json:"source"`
			ID     string `json:"id"`
			Guide  string `json:"guide"` // "" lets the playlist decide again
		}
		if !readJSON(w, r, &body) {
			return
		}
		reply(w, nil, a.SetGuideMatch(body.Source, body.ID, body.Guide))
	})
}
