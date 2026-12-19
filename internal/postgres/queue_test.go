package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Advance only the selected test action to the due side of the database clock.
func expire(t *testing.T, s postgres.Store, tenant, lead string) {
	t.Helper()
	result, err := s.Pool.Exec(t.Context(), `UPDATE lead_actions SET available_at=now()-interval '1 second' WHERE tenant_id=$1 AND lead_id=$2`, tenant, lead)
	if err != nil || result.RowsAffected() != 1 {
		t.Fatal(err)
	}
}

func TestLeaseFence(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := s.Accept(ctx, relay.Event{TenantID: "a", LeadID: "l", EventID: "e"}); err != nil {
		t.Fatal(err)
	}
	a, ok, err := s.Take(ctx, "a")
	if err != nil || !ok || a.Recover || a.Lease == "" {
		t.Fatal(a, err)
	}
	if _, ok, err = s.Pending(ctx, "a", "l"); err != nil || ok {
		t.Fatal("manual bypass", err)
	}
	expire(t, s, "a", "l")
	stale := relay.Resolution{Decision: relay.Done, Source: "create", Evidence: relay.Evidence{Authoritative: true, Settled: true, Matches: 1}}
	if s.Resolve(ctx, a, stale) == nil {
		t.Fatal("expired lease resolved")
	}
	b, ok, err := s.Take(ctx, "a")
	if err != nil || !ok || !b.Recover || b.Lease == a.Lease || b.Token != a.Token {
		t.Fatal(b, err)
	}
	if s.Resolve(ctx, a, stale) == nil {
		t.Fatal("old lease resolved")
	}
	if err = s.Resolve(ctx, b, relay.Resolution{Decision: relay.Review, Source: "unavailable"}); err != nil {
		t.Fatal(err)
	}
	if s.Resolve(ctx, a, stale) == nil {
		t.Fatal("overwrote review")
	}
}

func enqueue(t *testing.T, s postgres.Store, tenant, lead string) {
	t.Helper()
	if _, err := s.Accept(t.Context(), relay.Event{TenantID: tenant, LeadID: lead, EventID: lead}); err != nil {
		t.Fatal(err)
	}
}

func TestQueueContention(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const n = 40
	enqueue(t, s, "b", "first")
	enqueue(t, s, "a", "first")
	expire(t, s, "a", "first")
	for i := range n {
		enqueue(t, s, "a", fmt.Sprintf("item%d", i))
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT 1 FROM lead_actions WHERE tenant_id='a' AND lead_id='first' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	fake := fakecrm.New()
	server := httptest.NewServer(fake)
	defer server.Close()
	w := relay.Worker{Ledger: s, Provider: crm.New(server.URL)}
	// More contenders than pool slots. The oldest row is locked throughout.
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			<-start
			for {
				_, worked, err := w.Step(ctx, "a")
				if err != nil {
					t.Error(err)
					return
				}
				if !worked {
					return
				}
			}
		})
	}
	close(start)
	wg.Wait()
	for i := range n {
		lead := fmt.Sprintf("item%d", i)
		if fake.Count("a", lead) != 1 {
			t.Fatal(lead)
		}
	}
	if fake.Count("b", "first") != 0 || fake.Count("a", "first") != 0 {
		t.Fatal("claimed outside eligible rows")
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	enqueue(t, s, "a", "new")
	for _, want := range []string{"first", "new"} {
		if lead, ok, err := w.Step(ctx, "a"); err != nil || !ok || lead != want {
			t.Fatal(lead, ok, err)
		}
	}
	var count int
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM lead_actions WHERE tenant_id='a' AND state='done' AND attempt_no=1`).Scan(&count); err != nil || count != n+2 {
		t.Fatal(count, err)
	}
	if b, err := s.Lookup(ctx, "b", "first"); err != nil || b.State != "ready" {
		t.Fatal(b, err)
	}
	t.Logf("%d actions completed once, locked head progressed before new work", count)
}

func TestQueueRetryBudget(t *testing.T) {
	s := testStore(t)
	enqueue(t, s, "a", "l")
	fake := fakecrm.New(fakecrm.Absent, fakecrm.Absent)
	server := httptest.NewServer(fake)
	defer server.Close()
	w := relay.Worker{Ledger: s, Provider: crm.New(server.URL)}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for i, want := range []string{"uncertain", "ready", "uncertain", "review"} {
		if i > 0 {
			expire(t, s, "a", "l")
		}
		if _, ok, err := w.Step(ctx, "a"); err != nil || !ok {
			t.Fatal(i, err)
		}
		if a, err := s.Lookup(ctx, "a", "l"); err != nil || a.State != want {
			t.Fatal(i, a, err)
		}
		if _, ok, err := w.Step(ctx, "a"); err != nil || ok {
			t.Fatal("unexpected immediate work", i, err)
		}
	}
	expire(t, s, "a", "l")
	if _, ok, err := w.Step(ctx, "a"); err != nil || ok || fake.Count("a", "l") != 0 {
		t.Fatal("budget exceeded", err)
	}
}

func TestQueueInterruption(t *testing.T) {
	for _, mode := range []string{"database", "shutdown", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			s := testStore(t)
			enqueue(t, s, "a", "l")
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			workerCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			pool, err := pgxpool.NewWithConfig(ctx, s.Pool.Config())
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			fake := fakecrm.New()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					fake.ServeHTTP(w, r)
					return
				}
				reply := httptest.NewRecorder()
				fake.ServeHTTP(reply, r)
				switch mode {
				case "database":
					pool.Close() // lose ledger access after commit
				case "shutdown":
					cancel()
					select {
					case <-r.Context().Done():
					case <-ctx.Done():
					}
					return
				case "disconnect":
					panic(http.ErrAbortHandler)
				}
				_, _ = w.Write(reply.Body.Bytes())
			}))
			defer server.Close()
			w := relay.Worker{Ledger: postgres.Store{Pool: pool}, Provider: crm.New(server.URL)}
			_, worked, err := w.Step(workerCtx, "a")
			if !worked || (mode == "shutdown" && !errors.Is(err, context.Canceled)) ||
				(mode == "database" && err == nil) || (mode == "disconnect" && err != nil) {
				t.Fatal(worked, err)
			}
			if a, err := s.Lookup(ctx, "a", "l"); err != nil || a.State != "uncertain" {
				t.Fatal(a, err)
			}
			expire(t, s, "a", "l")
			w.Ledger = s
			if _, ok, err := w.Step(ctx, "a"); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if a, err := s.Lookup(ctx, "a", "l"); err != nil || a.State != "done" || fake.Count("a", "l") != 1 {
				t.Fatal(a, err)
			}
		})
	}
}

// Hold the first reply after commit while a second worker verifies the effect.
func TestLateWorkerReply(t *testing.T) {
	s := testStore(t)
	enqueue(t, s, "a", "l")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fake := fakecrm.New()
	committed := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(fake)
	defer server.Close()
	client := crm.New(server.URL)
	provider := delayedClient{client, committed, release}
	old := relay.Worker{Ledger: s, Provider: provider}
	finished := make(chan error, 1)
	go func() { _, _, err := old.Step(ctx, "a"); finished <- err }()
	select {
	case <-committed:
	case err := <-finished:
		t.Fatal("early exit", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	expire(t, s, "a", "l")
	next := relay.Worker{Ledger: s, Provider: client}
	if _, ok, err := next.Step(ctx, "a"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	close(release)
	if err := <-finished; err == nil || ctx.Err() != nil {
		t.Fatal("late worker was not fenced", err)
	}
	var source string
	err := s.Pool.QueryRow(ctx, `SELECT evidence_source FROM delivery_attempts
 WHERE tenant_id='a' AND lead_id='l' AND attempt_no=1 AND outcome='done'`).Scan(&source)
	if err != nil || source != "lookup" || fake.Count("a", "l") != 1 {
		t.Fatal(source, err)
	}
}

type delayedClient struct {
	crm.Client
	committed, release chan struct{}
}

func (c delayedClient) Create(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	e, err := c.Client.Create(ctx, a)
	if err != nil {
		return e, err
	}
	close(c.committed)
	select {
	case <-c.release:
		return e, nil
	case <-ctx.Done():
		return e, ctx.Err()
	}
}
