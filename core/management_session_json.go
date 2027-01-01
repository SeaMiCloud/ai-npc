package core

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// Compress the session payload before sending headers so a rejected or tiny
// response can still use the ordinary JSON path. Keep this off endpoints
// that return credentials or echo untrusted input alongside credentials.
func sessionJSON(w http.ResponseWriter, r *http.Request, data any) {
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsSessionGzip(r.Header.Values("Accept-Encoding")) {
		mgmtJSON(w, http.StatusOK, data)
		return
	}
	payload, err := json.Marshal(map[string]any{"ok": true, "data": data})
	if err != nil {
		mgmtError(w, http.StatusInternalServerError, "could not encode session data")
		return
	}
	if len(payload) >= 1024 {
		var compressed bytes.Buffer
		z, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
		if _, err := z.Write(payload); err != nil {
			slog.Debug("could not compress session response", "error", err)
		} else if err := z.Close(); err == nil && compressed.Len() < len(payload) {
			w.Header().Set("Content-Encoding", "gzip")
			payload = compressed.Bytes()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	if _, err := w.Write(payload); err != nil {
		slog.Debug("could not send session response", "error", err)
	}
}

func acceptsSessionGzip(values []string) bool {
	for _, value := range values {
		for _, entry := range strings.Split(value, ",") {
			coding, parameters, _ := strings.Cut(entry, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			key, q, hasQuality := strings.Cut(strings.TrimSpace(parameters), "=")
			if !hasQuality || !strings.EqualFold(strings.TrimSpace(key), "q") {
				return true
			}
			quality, err := strconv.ParseFloat(strings.TrimSpace(q), 64)
			return err == nil && quality > 0 && quality <= 1
		}
	}
	return false
}
