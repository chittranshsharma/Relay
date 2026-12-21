// Package api exposes the loopback-only intake API. Tenant IDs are namespaces,
// not credentials. Never expose this handler as a public webhook receiver.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/chittranshsharma/Relay/internal/relay"
)

type Store interface {
	Ready(context.Context) error
	Accept(context.Context, relay.Event) (relay.Receipt, error)
	Lookup(context.Context, string, string) (relay.Action, error)
}

func New(s Store) http.Handler { return routes(s, nil) }

func routes(s Store, identity *identity) http.Handler {
	mux := http.NewServeMux()
	reader, ok := s.(inboxReader)
	if ok {
		registerInbox(mux, reader, identity)
	}
	site := newSite(ok)
	mux.Handle("GET /{$}", site)
	mux.Handle("GET /site/", site)
	mux.Handle("GET /audit", site)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"status": "up"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if s.Ready(ctx) != nil {
			fail(w, 503, "store_unavailable")
			return
		}
		respond(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("POST /v1/tenants/{tenant}/events", func(w http.ResponseWriter, r *http.Request) {
		if identity != nil && !identity.authorize(w, r) {
			return
		}
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || kind != "application/json" {
			fail(w, 415, "expected_json")
			return
		}
		e, err := parseEvent(r.PathValue("tenant"), http.MaxBytesReader(w, r.Body, 4096))
		if err != nil {
			var size *http.MaxBytesError
			if errors.As(err, &size) {
				fail(w, 413, "body_too_large")
			} else {
				fail(w, 400, "invalid_event")
			}
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, err := s.Accept(ctx, e)
		if errors.Is(err, relay.ErrConflict) {
			fail(w, 409, "event_id_conflict")
			return
		}
		if err != nil {
			fail(w, 503, "store_unavailable")
			return
		}
		code := http.StatusOK
		if result.NewAction {
			code = http.StatusAccepted
		}
		respond(w, code, result)
	})
	mux.HandleFunc("GET /v1/tenants/{tenant}/leads/{lead}", func(w http.ResponseWriter, r *http.Request) {
		if identity != nil && !identity.authorize(w, r) {
			return
		}
		t, l := r.PathValue("tenant"), r.PathValue("lead")
		if !relay.ValidID(t) || !relay.ValidID(l) {
			fail(w, 400, "invalid_identifier")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		a, err := s.Lookup(ctx, t, l)
		if errors.Is(err, relay.ErrNotFound) {
			fail(w, 404, "not_found")
			return
		}
		if err != nil {
			fail(w, 503, "store_unavailable")
			return
		}
		respond(w, 200, a)
	})
	return mux
}

// Read exact keys once each. A normal struct decode accepts case aliases and
// silently overwrites duplicate fields, which could change an action's identity.
func parseEvent(tenant string, body io.Reader) (relay.Event, error) {
	var e relay.Event
	e.TenantID = tenant
	dec := json.NewDecoder(body)
	start, err := dec.Token()
	if err != nil {
		return e, err
	}
	if start != json.Delim('{') || !relay.ValidID(tenant) {
		return e, relay.ErrInvalid
	}
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return e, err
		}
		var value string
		if err = dec.Decode(&value); err != nil {
			return e, err
		}
		if !relay.ValidID(value) {
			return e, relay.ErrInvalid
		}
		switch {
		case name == "event_id" && e.EventID == "":
			e.EventID = value
		case name == "lead_id" && e.LeadID == "":
			e.LeadID = value
		default:
			return e, relay.ErrInvalid
		}
	}
	end, err := dec.Token()
	if err != nil {
		return e, err
	}
	if end != json.Delim('}') || e.EventID == "" || e.LeadID == "" {
		return e, relay.ErrInvalid
	}
	if _, err = dec.Token(); err == nil {
		return e, relay.ErrInvalid
	} else if !errors.Is(err, io.EOF) {
		return e, err
	}
	return e, nil
}

func fail(w http.ResponseWriter, code int, reason string) {
	respond(w, code, map[string]string{"error": reason})
}
func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
