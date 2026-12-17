package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chittranshsharma/Relay/internal/relay"
)

type fakeStore struct {
	calls int
	err   error
}

func (s *fakeStore) Ready(context.Context) error { return s.err }
func (s *fakeStore) Accept(_ context.Context, e relay.Event) (relay.Receipt, error) {
	s.calls++
	return relay.Receipt{Action: relay.Action{TenantID: e.TenantID, LeadID: e.LeadID, State: "ready"}, NewEvent: true, NewAction: true}, s.err
}
func (s *fakeStore) Lookup(context.Context, string, string) (relay.Action, error) {
	return relay.Action{}, s.err
}

func TestRequestBoundary(t *testing.T) {
	const valid = `{"event_id":"e-1","lead_id":"l_5"}`
	cases := []struct {
		body string
		code int
	}{
		{valid, 202},
		{`{}`, 400}, {`[]`, 400}, {`null`, 400}, {`{"event_id":"x"}`, 400},
		{valid + valid, 400}, {valid + " !", 400},
		{`{"event_id":2,"lead_id":"x"}`, 400},
		{`{"event_id":null,"lead_id":"x"}`, 400},
		{`{"event_id":"x","lead_id":"b","other":"c"}`, 400},
		{`{"event_id":"x","lead_id":"b","lead_id":"c"}`, 400},
		{`{"EVENT_ID":"x","lead_id":"b"}`, 400},
		{`{"event_id":"x","lead_id":"bad id"}`, 400},
		{strings.Replace(valid, "e-1", strings.Repeat("z", 65), 1), 400},
		{valid + strings.Repeat(" ", 4096), 413},
	}
	for _, tc := range cases {
		s := &fakeStore{}
		r := httptest.NewRequest("POST", "/v1/tenants/a/events", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		w := httptest.NewRecorder()
		New(s).ServeHTTP(w, r)
		if w.Code != tc.code || (s.calls == 1) != (tc.code == 202) {
			t.Errorf("body %.60q status %d, calls %d", tc.body, w.Code, s.calls)
		}
	}
}

func TestUnavailable(t *testing.T) {
	h := New(&fakeStore{err: errors.New("private details")})
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 503, "/v1/tenants/a/leads/x": 503} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want || strings.Contains(w.Body.String(), "private details") {
			t.Errorf("%s returned %d %s", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/tenants/a/events", nil))
	if w.Code != 415 {
		t.Fatal(w.Code)
	}
}
