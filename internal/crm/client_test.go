package crm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/relay"
)

func TestRejectUnsafeEvidence(t *testing.T) {
	a := relay.Attempt{Tenant: "a", Lead: "l", Token: "t"}
	for _, body := range []string{"", "/create/a/l/t current settled", "/create/b/l/t current settled 1", "/create/a/l/t current settled -1", "/create/a/l/t current settled 0 extra", "/create/a/l/t current settled 2147483648"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := New(server.URL).Lookup(t.Context(), a)
		server.Close()
		if err == nil {
			t.Fatal(body)
		}
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			t.Error("followed redirect")
		}
		http.Redirect(w, r, "/next", 307)
	}))
	defer redirect.Close()
	if _, err := New(redirect.URL).Create(t.Context(), a); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestRequestDeadline(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	_, err := New(server.URL).Create(ctx, relay.Attempt{Tenant: "a", Lead: "l", Token: "t"})
	if err == nil || ctx.Err() != nil {
		t.Fatal("expected client deadline", err)
	}
}
