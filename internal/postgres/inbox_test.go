package postgres_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/relay"
)

func TestInbox(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	for i := 0; i < 27; i++ {
		id := fmt.Sprintf("lead_%02d", i)
		if _, err := s.Accept(ctx, relay.Event{TenantID: "demo", LeadID: id, EventID: "event_" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Accept(ctx, relay.Event{TenantID: "other", LeadID: "lead_00", EventID: "private"}); err != nil {
		t.Fatal(err)
	}
	a, ok, err := s.Claim(ctx, "demo", "lead_00")
	if !ok || err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 32)
	h, err := api.ForTenant(s, "demo", token)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, auth bool, want int) string {
		r := httptest.NewRequest("GET", "/v1/tenants/"+path, nil)
		if auth {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, suffix := range []string{"/deliveries", "/leads/lead_00/timeline"} {
		get("demo"+suffix, false, 401)
		get("other"+suffix, true, 403)
	}
	for _, q := range []string{"?state=x", "?page=-1", "?page=0", "?q=%25"} {
		get("demo/deliveries"+q, true, 400)
	}
	get("demo/leads/absent/timeline", true, 404)
	history := get("demo/leads/lead_00/timeline", true, 200)
	if strings.Contains(history, a.Token) || strings.Contains(history, "private") || !strings.Contains(history, "event_lead_00") || !strings.Contains(history, "attempt") {
		t.Fatal(history)
	}
	seen := map[string]bool{}
	for page, n := range []int{25, 2} {
		var result relay.Inbox
		if err := json.Unmarshal([]byte(get(fmt.Sprintf("demo/deliveries?page=%d", page+1), true, 200)), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Items) != n || result.Ready != 26 || result.Uncertain != 1 {
			t.Fatal(result)
		}
		for _, item := range result.Items {
			if seen[item.LeadID] {
				t.Fatal("duplicate")
			}
			seen[item.LeadID] = true
		}
	}
	var result relay.Inbox
	err = json.Unmarshal([]byte(get("demo/deliveries?q=LEAD_0&state=uncertain", true, 200)), &result)
	if err != nil || len(result.Items) != 1 || result.Items[0].LeadID != "lead_00" || result.Items[0].Attempts != 1 || result.Ready != 9 {
		t.Fatal(result, err)
	}
}
