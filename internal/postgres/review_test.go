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
	"github.com/chittranshsharma/Relay/internal/relay"
)

func TestAuditedRecheck(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	fake := fakecrm.New(fakecrm.Late)
	server := httptest.NewServer(fake)
	defer server.Close()
	client := crm.New(server.URL)
	w := relay.Worker{Ledger: s, Provider: client}
	enqueue(t, s, "a", "l")
	enqueue(t, s, "b", "l")
	if err := w.Send(ctx, "a", "l"); err != nil {
		t.Fatal(err)
	}
	if err := w.Recover(ctx, "a", "l"); err != nil {
		t.Fatal(err)
	}
	a, err := s.ReviewedAttempt(ctx, "a", "l")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = relay.Recheck(ctx, s, client, "b", "l", "op"); !errors.Is(err, relay.ErrNotReview) {
		t.Fatal(err)
	}
	if d, err := relay.Recheck(ctx, s, client, "a", "l", "op1"); err != nil || d != relay.Review {
		t.Fatal(d, err)
	}
	// An invalid audit entry must roll back its action update.
	invalid := relay.Resolution{Decision: relay.Done, Source: "lookup", Evidence: relay.Evidence{Authoritative: true, Settled: false, Matches: 1}}
	if err = s.RecordReview(ctx, a, "op", invalid); err == nil {
		t.Fatal("accepted unsettled evidence")
	}
	if action, err := s.Lookup(ctx, "a", "l"); err != nil || action.State != "review" {
		t.Fatal(action, err)
	}
	fake.FinishLate()
	if d, err := relay.Recheck(ctx, s, client, "a", "l", "op2"); err != nil || d != relay.Done {
		t.Fatal(d, err)
	}
	if err = s.RecordReview(ctx, a, "stale", relay.Resolution{Decision: relay.Review, Source: "unavailable"}); !errors.Is(err, relay.ErrNotReview) {
		t.Fatal(err)
	}
	if err = w.Send(ctx, "a", "l"); err != nil || fake.Count("a", "l") != 1 {
		t.Fatal(err)
	}
	entries, err := s.Timeline(ctx, "a", "l")
	if err != nil || len(entries) != 5 {
		t.Fatal(entries, err)
	}
	for i, kind := range []string{"event", "attempt", "decision", "recheck", "recheck"} {
		if entries[i].Kind != kind {
			t.Fatal(entries)
		}
	}
	if entries[2].Outcome != "review" || entries[3].Actor != "op1" || entries[3].Outcome != "review" || entries[4].Actor != "op2" || entries[4].Outcome != "done" || entries[4].Matches == nil || *entries[4].Matches != 1 {
		t.Fatal(entries)
	}
	if other, err := s.Timeline(ctx, "b", "l"); err != nil || len(other) != 1 {
		t.Fatal(other, err)
	}
	if _, err = s.Timeline(ctx, "c", "l"); !errors.Is(err, relay.ErrNotFound) {
		t.Fatal(err)
	}
}

type unavailable struct{}

func (unavailable) Lookup(context.Context, relay.Attempt) (relay.Evidence, error) {
	return relay.Evidence{}, errors.New("offline")
}

func TestReviewRetryBudget(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fake := fakecrm.New(fakecrm.Absent, fakecrm.Absent)
	server := httptest.NewServer(fake)
	defer server.Close()
	client := crm.New(server.URL)
	w := relay.Worker{Ledger: s, Provider: client}
	enqueue(t, s, "a", "l")
	for i, want := range []relay.Decision{relay.Retry, relay.Review} {
		if i > 0 {
			expire(t, s, "a", "l")
		}
		if err := w.Send(ctx, "a", "l"); err != nil {
			t.Fatal(err)
		}
		a, ok, err := s.Pending(ctx, "a", "l")
		if err != nil || !ok {
			t.Fatal(a, err)
		}
		if err = s.Resolve(ctx, a, relay.Resolution{Decision: relay.Review, Source: "unavailable"}); err != nil {
			t.Fatal(err)
		}
		if d, err := relay.Recheck(ctx, s, unavailable{}, "a", "l", "op"); err != nil || d != relay.Review {
			t.Fatal(d, err)
		}
		if d, err := relay.Recheck(ctx, s, client, "a", "l", "op"); err != nil || d != want {
			t.Fatal(d, err)
		}
	}
	if a, err := s.Lookup(ctx, "a", "l"); err != nil || a.State != "review" || fake.Count("a", "l") != 0 {
		t.Fatal(a, err)
	}
}

func TestReviewUpgrade(t *testing.T) {
	s := emptyStore(t)
	applyBaseline(t, s, 4)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id := relay.Snapshot{Tenant: "a", Name: "batch", Digest: strings.Repeat("0", 64), Total: 3}
	if _, err := s.Cursor(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Advance(ctx, id, 0, 2); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if pos, err := s.Cursor(ctx, id); err != nil || pos != 2 {
		t.Fatal(pos, err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE relay_migrations SET sha256='modified' WHERE version=5"); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "005 checksum") {
		t.Fatal(err)
	}
}
