package api

import (
	"embed"
	"html/template"
	"net/http"

	"github.com/chittranshsharma/Relay/internal/relay"
)

//go:embed site/*
var assets embed.FS
var landing = template.Must(template.ParseFS(assets, "site/index.html"))

// Site serves the landing page, browser audit and synthetic demo without a ledger.
func Site() http.Handler { return newSite(false) }
func newSite(dashboard bool) http.Handler {
	mux := http.NewServeMux()
	files := http.FileServerFS(assets)
	for _, file := range []string{"audit.css", "workspace.css", "courier.png", "style.css", "manrope.woff2", "fraunces.woff2", "fraunces-LICENSE.txt", "manrope-LICENSE.txt"} {
		mux.Handle("GET /site/"+file, files)
	}
	for _, file := range []string{"audit.mjs", "audit-core.mjs", "compare.mjs", "agency.mjs", "agency-ui.mjs", "workspace.mjs", "backup.mjs", "workspace-ui.mjs"} {
		mux.HandleFunc("GET /site/"+file, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			files.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("GET /audit", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, assets, "site/audit.html")
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		_ = landing.Execute(w, struct {
			Dashboard bool
			Scenarios []relay.Scenario
		}{dashboard, relay.Scenarios()})
	})
	return mux
}
