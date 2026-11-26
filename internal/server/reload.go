package server

import "net/http"

// reloadRoutes: the BuketMatik plugin inside Enigma2 reloads the channel
// lists itself when the receiver's web interface could not (see
// app.reloadLists). Its watcher asks every few seconds and acknowledges the
// request it carried out.
func (s *server) reloadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/reload-request", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.app.ReloadRequest())
	})
	mux.HandleFunc("POST /api/reload-request", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Done uint64 `json:"done"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		s.app.ReloadDone(body.Done)
		writeJSON(w, http.StatusOK, s.app.ReloadRequest())
	})
}
