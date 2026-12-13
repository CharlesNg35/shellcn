package hostmonitor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

const maxControlBody = 64 * 1024

func registerControl(mux *http.ServeMux, backend Backend) {
	mux.HandleFunc("GET /drives", jsonEndpoint(backend.Drives))
	c, ok := backend.(Controller)
	if !ok {
		return
	}
	mux.HandleFunc("POST /processes/signal", controlEndpoint(c.SignalProcess))
	mux.HandleFunc("POST /processes/renice", controlEndpoint(c.ReniceProcess))
	mux.HandleFunc("POST /services/control", controlEndpoint(c.ControlService))
	mux.HandleFunc("GET /services/journal", journalEndpoint(c))
}

func controlEndpoint[T any](fn func(context.Context, T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req T
		dec := json.NewDecoder(io.LimitReader(r.Body, maxControlBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeAgentError(w, failure(ErrInvalid, "malformed request: %v", err))
			return
		}
		if err := fn(r.Context(), req); err != nil {
			writeAgentError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func journalEndpoint(c Controller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tail, _ := strconv.Atoi(q.Get("tail"))
		stream, err := c.ServiceJournal(r.Context(), JournalQuery{
			Unit: q.Get("unit"), Tail: tail, Since: q.Get("since"), Follow: q.Get("follow") == "1",
		})
		if err != nil {
			writeAgentError(w, err)
			return
		}
		defer func() { _ = stream.Close() }()
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 32*1024)
		for {
			n, err := stream.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if err != nil {
				return
			}
		}
	}
}

func writeAgentError(w http.ResponseWriter, err error) {
	kind, status := errorKind(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(agentError{Kind: kind, Error: err.Error()})
}
