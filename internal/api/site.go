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

// Site serves the public explanation and synthetic demo without a ledger.
func Site() http.Handler { return newSite(false) }
func newSite(dashboard bool) http.Handler {
	mux := http.NewServeMux()
	files := http.FileServerFS(assets)
	for _, file := range []string{"courier.png", "style.css", "manrope.woff2", "fraunces.woff2", "fraunces-LICENSE.txt", "manrope-LICENSE.txt"} {
		mux.Handle("GET /site/"+file, files)
	}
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
