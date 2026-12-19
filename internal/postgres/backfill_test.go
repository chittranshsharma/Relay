package postgres_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/chittranshsharma/Relay/internal/snapshot"
)

const missingTrace = "a,batch1\ndone,done\npending,pending\nmissing,missing\nmissing,missing\nlast,last\n"

// Exit without cleanup after intake has committed the second page.
type crashBeforeAdvance struct{ postgres.Store }

func (c crashBeforeAdvance) Advance(ctx context.Context, id relay.Snapshot, from, to int) error {
	if from == 2 && to == 4 {
		os.Exit(86)
	}
	return errors.New("unexpected cursor")
}

func TestBackfillCrash(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	open := func() *snapshot.File {
		f, err := snapshot.Read(strings.NewReader(missingTrace))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if schema := os.Getenv("RELAY_TEST_BACKFILL_SCHEMA"); schema != "" {
		s := childStore(t, schema)
		_, err := relay.Backfill(ctx, crashBeforeAdvance{s}, "a", open(), 2)
		t.Fatalf("expected crash: %v", err)
	}
	s := testStore(t)
	fake := fakecrm.New()
	server := httptest.NewServer(fake)
	defer server.Close()
	worker := relay.Worker{Ledger: s, Provider: crm.New(server.URL)}
	enqueue(t, s, "a", "done")
	enqueue(t, s, "a", "pending")
	enqueue(t, s, "b", "missing")
	if err := worker.Send(ctx, "a", "done"); err != nil {
		t.Fatal(err)
	}
	pending, ok, err := s.Claim(ctx, "a", "pending")
	if err != nil || !ok {
		t.Fatal(err)
	}
	first, err := relay.Backfill(ctx, s, "a", open(), 2)
	if err != nil || first.Position != 2 || first.NewActions != 0 || first.Complete {
		t.Fatal(first, err)
	}
	if _, err = s.Lookup(ctx, "a", "missing"); !errors.Is(err, relay.ErrNotFound) {
		t.Fatal("gap expected")
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBackfillCrash$")
	cmd.Env = append(os.Environ(), "RELAY_TEST_BACKFILL_SCHEMA="+s.Pool.Config().ConnConfig.RuntimeParams["search_path"])
	var exit *exec.ExitError
	if err = cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 86 {
		t.Fatal("child failed to reach barrier", err)
	}
	pos, err := s.Cursor(ctx, open().ID())
	if err != nil || pos != 2 {
		t.Fatal(pos, err)
	}
	if a, err := s.Lookup(ctx, "a", "missing"); err != nil || a.State != "ready" {
		t.Fatal(a, err)
	}
	for i, want := range []relay.Progress{
		{Position: 4, Scanned: 3},
		{Position: 5, Scanned: 2, NewActions: 1, NewEvents: 1, Complete: true},
		{Position: 5, Complete: true},
	} {
		got, err := relay.Backfill(ctx, s, "a", open(), 2)
		if err != nil || got != want {
			t.Fatal(i, got, want, err)
		}
	}
	if a, ok, err := s.Pending(ctx, "a", "pending"); err != nil || !ok || a != pending {
		t.Fatal(a, err)
	}
	if a, err := s.Lookup(ctx, "a", "done"); err != nil || a.State != "done" {
		t.Fatal(a, err)
	}
	if a, err := s.Lookup(ctx, "b", "missing"); err != nil || a.State != "ready" {
		t.Fatal(a, err)
	}
	if _, err = s.Lookup(ctx, "b", "last"); !errors.Is(err, relay.ErrNotFound) {
		t.Fatal("tenant leak")
	}
	if err = worker.Send(ctx, "a", "missing"); err != nil {
		t.Fatal(err)
	}
	if err = worker.Send(ctx, "a", "missing"); err != nil {
		t.Fatal(err)
	}
	var events, actions int
	err = s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM source_events WHERE tenant_id='a'),count(*) FROM lead_actions WHERE tenant_id='a'`).Scan(&events, &actions)
	if err != nil || events != 4 || actions != 4 || fake.Count("a", "missing") != 1 || fake.Count("b", "missing") != 0 {
		t.Fatal(events, actions, err)
	}
	t.Logf("crash cursor=%d final cursor=5 events=%d actions=%d recovered CRM rows=%d", pos, events, actions, fake.Count("a", "missing"))
}

func TestBackfillGuards(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	read := func(raw string) *snapshot.File {
		f, err := snapshot.Read(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := read(missingTrace)
	if _, err := relay.Backfill(ctx, s, "b", f, 2); !errors.Is(err, relay.ErrPage) {
		t.Fatal(err)
	}
	if _, err := relay.Backfill(ctx, s, "a", f, 2); err != nil {
		t.Fatal(err)
	}
	changed := read(strings.Replace(missingTrace, "missing,missing", "other,other", 1))
	if _, err := relay.Backfill(ctx, s, "a", changed, 2); !errors.Is(err, relay.ErrSnapshotChanged) {
		t.Fatal(err)
	}
	if _, err := s.Lookup(ctx, "a", "other"); !errors.Is(err, relay.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Advance(ctx, f.ID(), 0, 1); !errors.Is(err, relay.ErrStaleCursor) {
		t.Fatal(err)
	}
	if err := s.Advance(ctx, f.ID(), 2, 1); !errors.Is(err, relay.ErrStaleCursor) {
		t.Fatal(err)
	}
	if pos, err := s.Cursor(ctx, f.ID()); err != nil || pos != 2 {
		t.Fatal(pos, err)
	}
	other := read("b,batch1\n")
	if p, err := relay.Backfill(ctx, s, "b", other, 2); err != nil || !p.Complete || p.Position != 0 {
		t.Fatal(p, err)
	}
	conflict := read("a,batch2\nnew,new\ndone,wrong\n")
	for range 2 {
		if _, err := relay.Backfill(ctx, s, "a", conflict, 2); !errors.Is(err, relay.ErrConflict) {
			t.Fatal(err)
		}
		if pos, err := s.Cursor(ctx, conflict.ID()); err != nil || pos != 0 {
			t.Fatal(pos, err)
		}
	}
	if _, err := s.Lookup(ctx, "a", "wrong"); !errors.Is(err, relay.ErrNotFound) {
		t.Fatal(err)
	}
	if a, err := s.Lookup(ctx, "a", "new"); err != nil || a.State != "ready" {
		t.Fatal(a, err)
	}
}

type racingSource struct {
	*snapshot.File
	arrived chan struct{}
	start   chan struct{}
}

func (r racingSource) Page(ctx context.Context, start, end int) ([]relay.Event, error) {
	r.arrived <- struct{}{}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.start:
	}
	return r.File.Page(ctx, start, end)
}

func TestConcurrentBackfill(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f, err := snapshot.Read(strings.NewReader(missingTrace))
	if err != nil {
		t.Fatal(err)
	}
	r := racingSource{f, make(chan struct{}, 2), make(chan struct{})}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := relay.Backfill(ctx, s, "a", r, 2); results <- err }()
	}
	for range 2 {
		select {
		case <-r.arrived:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(r.start)
	counts := map[error]int{}
	for range 2 {
		counts[<-results]++
	}
	if counts[nil] != 1 || counts[relay.ErrStaleCursor] != 1 {
		t.Fatal(counts)
	}
	if pos, err := s.Cursor(ctx, f.ID()); err != nil || pos != 2 {
		t.Fatal(pos, err)
	}
	var n int
	if err = s.Pool.QueryRow(ctx, "SELECT count(*) FROM lead_actions WHERE tenant_id='a'").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestSnapshotUpgrade(t *testing.T) {
	s := emptyStore(t)
	applyBaseline(t, s, 3)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	enqueue(t, s, "a", "l")
	a, ok, err := s.Take(ctx, "a")
	if err != nil || !ok {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var lease string
	err = s.Pool.QueryRow(ctx, "SELECT lease_id::text FROM lead_actions WHERE tenant_id='a' AND lead_id='l' AND state='uncertain'").Scan(&lease)
	if err != nil || lease != a.Lease {
		t.Fatal(lease, err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE relay_migrations SET sha256='modified' WHERE version=4"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "004 checksum") {
		t.Fatal(err)
	}
}
