package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/chittranshsharma/Relay/internal/relay"
)

type inboxReader interface {
	Inbox(context.Context, string, string, string, int) (relay.Inbox, error)
	Timeline(context.Context, string, string) ([]relay.Entry, error)
}

func registerInbox(mux *http.ServeMux, s inboxReader, id *identity) {
	mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, assets, "site/inbox.html")
	})
	for _, name := range []string{"inbox.css", "inbox.js"} {
		mux.Handle("GET /site/"+name, http.FileServerFS(assets))
	}
	read := func(timeline bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if id != nil && !id.authorize(w, r) {
				return
			}
			tenant, lead := r.PathValue("tenant"), r.PathValue("lead")
			if !relay.ValidID(tenant) || timeline && !relay.ValidID(lead) {
				fail(w, 400, "invalid_identifier")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			var result any
			var err error
			if timeline {
				result, err = s.Timeline(ctx, tenant, lead)
			} else {
				q := r.URL.Query()
				search, state := q.Get("q"), q.Get("state")
				page := 1
				if q.Has("page") {
					page, err = strconv.Atoi(q.Get("page"))
				}
				if err != nil || page < 1 || page > 1000000 || search != "" && !relay.ValidID(search) {
					fail(w, 400, "invalid_filter")
					return
				}
				switch state {
				case "", "ready", "uncertain", "review", "done":
				default:
					fail(w, 400, "invalid_filter")
					return
				}
				result, err = s.Inbox(ctx, tenant, search, state, page)
			}
			if errors.Is(err, relay.ErrNotFound) {
				fail(w, 404, "not_found")
				return
			}
			if err != nil {
				fail(w, 503, "store_unavailable")
				return
			}
			respond(w, 200, result)
		}
	}
	mux.HandleFunc("GET /v1/tenants/{tenant}/deliveries", read(false))
	mux.HandleFunc("GET /v1/tenants/{tenant}/leads/{lead}/timeline", read(true))
}
