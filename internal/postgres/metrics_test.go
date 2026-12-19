package postgres_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
)

func TestTenantStats(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	check := func(tenant string, want postgres.Stats) {
		t.Helper()
		got, err := s.Stats(ctx, tenant)
		if err != nil || got != want {
			t.Fatalf("%s got %+v want %+v error %v", tenant, got, want, err)
		}
	}
	if _, err := s.Stats(ctx, "bad id"); !errors.Is(err, relay.ErrInvalid) {
		t.Fatal(err)
	}
	check("a", postgres.Stats{})
	enqueue(t, s, "b", "first")
	enqueue(t, s, "a", "first")
	enqueue(t, s, "a", "second")
	if _, err := s.Accept(ctx, relay.Event{TenantID: "a", LeadID: "first", EventID: "more"}); err != nil {
		t.Fatal(err)
	}
	id := relay.Snapshot{Tenant: "a", Name: "export", Digest: strings.Repeat("1", 64), Total: 4}
	if _, err := s.Cursor(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Advance(ctx, id, 0, 1); err != nil {
		t.Fatal(err)
	}
	check("a", postgres.Stats{Events: 3, Actions: 2, Ready: 2, DueSend: 2, OpenSnapshots: 1, Remaining: 3})
	fake := fakecrm.New(fakecrm.Late)
	server := httptest.NewServer(fake)
	defer server.Close()
	client := crm.New(server.URL)
	worker := relay.Worker{Ledger: s, Provider: client}
	if err := worker.Send(ctx, "a", "first"); err != nil {
		t.Fatal(err)
	}
	expire(t, s, "a", "first")
	check("a", postgres.Stats{Events: 3, Actions: 2, Ready: 1, DueSend: 1, Uncertain: 1, DueLookup: 1, Attempts: 1, OpenSnapshots: 1, Remaining: 3})
	if err := worker.Recover(ctx, "a", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := relay.Recheck(ctx, s, unavailable{}, "a", "first", "op"); err != nil {
		t.Fatal(err)
	}
	fake.FinishLate()
	if _, err := relay.Recheck(ctx, s, client, "a", "first", "op"); err != nil {
		t.Fatal(err)
	}
	if err := s.Advance(ctx, id, 1, 4); err != nil {
		t.Fatal(err)
	}
	check("a", postgres.Stats{Events: 3, Actions: 2, Ready: 1, DueSend: 1, Done: 1, Attempts: 1, LookupDone: 1, Unavailable: 1, Rechecks: 2})
	check("b", postgres.Stats{Events: 1, Actions: 1, Ready: 1, DueSend: 1})
}
