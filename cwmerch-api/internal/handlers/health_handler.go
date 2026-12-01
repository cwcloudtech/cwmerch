package handlers

import "net/http"

// Health is a liveness probe: no dependency checks, just confirms the
// process is up and serving requests.
func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "alive": true})
}

// Ping is GET (and HEAD) /ping and /v1/ping: "pong" in plain text, for the
// uptime probes that expect it (the former StylDecor API answered so).
func Ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte("pong"))
	}
}
