package server

import (
	"net/http"

	"buketmatik/internal/app"
)

// pluginRoutes: the BuketMatik plugin inside Enigma2 asks every few seconds
// what there is to do and reports what it did (app/plugin.go). The guard
// lets only the receiver itself in.
func (s *server) pluginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/plugin/poll", func(w http.ResponseWriter, r *http.Request) {
		var p app.PluginPoll
		if !readJSON(w, r, &p) {
			return
		}
		writeJSON(w, http.StatusOK, s.app.PluginPoll(p))
	})
}
