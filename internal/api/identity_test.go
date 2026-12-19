package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTenantIdentity(t *testing.T) {
	token := strings.Repeat("x", 32)
	s := &fakeStore{}
	h, err := ForTenant(s, "a", token)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tenant, header string
		want           int
	}{
		{"a", "", 401}, {"a", "Bearer wrong", 401}, {"b", "Bearer " + token, 403}, {"a", "Bearer " + token, 200},
	} {
		for _, method := range []string{"GET", "POST"} {
			path := "/v1/tenants/" + tc.tenant + "/leads/l"
			want := tc.want
			if method == "POST" {
				path = "/v1/tenants/" + tc.tenant + "/events"
				if want == 200 {
					want = 202
				}
			}
			req := httptest.NewRequest(method, path, strings.NewReader(`{"event_id":"e","lead_id":"l"}`))
			req.Header.Set("Content-Type", "application/json")
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatal(method, w.Code, want)
			}
		}
	}
	if s.calls != 1 {
		t.Fatal(s.calls)
	}
}
