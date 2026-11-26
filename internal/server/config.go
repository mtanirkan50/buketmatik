package server

import (
	"errors"
	"io"
	"net/http"

	"buketmatik/internal/i18n"
)

// maxConfigFile is far above any real settings file (a few kB).
const maxConfigFile = 1 << 20

// configRoutes: load a settings file from the web interface and save the
// receiver's setup as one.
func (s *server) configRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfigFile))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": i18n.T("The file is larger than %d MB", maxConfigFile>>20)})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": i18n.T("No file was chosen")})
			return
		}
		if len(data) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": i18n.T("The file is empty")})
			return
		}
		if err := s.app.LoadConfigFile(data); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/config/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="buketmatik-config.xml"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(s.app.ExportConfig())
	})
	// The language chosen by hand: "auto", "tr", "de" or "en".
	mux.HandleFunc("PUT /api/language", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Language string `json:"language"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if err := s.app.SetLanguage(body.Language); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"lang": i18n.Lang(), "override": i18n.Override()})
	})
}
