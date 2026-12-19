package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
)

// Each Step owns its own timer. The client sees no fault labels or oracle data.
type timedClient struct {
	crm.Client
	httpTime time.Duration
}

func (c *timedClient) Create(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	start := time.Now()
	e, err := c.Client.Create(ctx, a)
	c.httpTime = time.Since(start)
	return e, err
}
func (c *timedClient) Lookup(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	start := time.Now()
	e, err := c.Client.Lookup(ctx, a)
	c.httpTime = time.Since(start)
	return e, err
}

type stepTime struct {
	start, end time.Time
	httpTime   time.Duration
}

// Drain due work concurrently. Only read the next deadline when all workers
// are idle, so in-flight resolutions cannot invalidate the wait.
func runQueue(ctx context.Context, s postgres.Store, client crm.Client, workers int) (map[string][]stepTime, error) {
	history := make(map[string][]stepTime)
	var mu sync.Mutex
	for {
		var wg sync.WaitGroup
		errs := make(chan error, workers)
		for range workers {
			wg.Go(func() {
				for {
					provider := &timedClient{Client: client}
					w := relay.Worker{Ledger: s, Provider: provider}
					start := time.Now()
					lead, worked, err := w.Step(ctx, trialTenant)
					end := time.Now()
					if err != nil {
						errs <- err
						return
					}
					if !worked {
						return
					}
					mu.Lock()
					history[lead] = append(history[lead], stepTime{start, end, provider.httpTime})
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		close(errs)
		if err := <-errs; err != nil {
			return nil, err
		}
		var delay *int64
		err := s.Pool.QueryRow(ctx, `SELECT ceil(extract(epoch FROM min(available_at)-statement_timestamp())*1000000)::bigint
 FROM lead_actions WHERE tenant_id=$1 AND state IN ('ready','uncertain')`, trialTenant).Scan(&delay)
		if err != nil {
			return nil, err
		}
		if delay == nil {
			return history, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(*delay) * time.Microsecond):
		}
	}
}

func TestLeasedComparison(t *testing.T) {
	if testing.Short() {
		t.Skip("requires real lease and retry deadlines")
	}
	cases := trace(*seed)
	for _, workers := range []int{1, 4} {
		t.Run(fmt.Sprintf("workers_%d", workers), func(t *testing.T) {
			s := testStore(t)
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			client, oracles, _ := prepareTrace(t, ctx, s, cases, true)
			start := time.Now()
			history, err := runQueue(ctx, s, client, workers)
			duration := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			m, err := s.Stats(ctx, trialTenant)
			if err != nil {
				t.Fatal(err)
			}
			want := postgres.Stats{Events: 36, Actions: 36, Attempts: 44, SecondAttempts: 8, Done: 20, Review: 16, LookupDone: 4, Unavailable: 4}
			if m != want {
				t.Fatalf("ledger %+v want %+v", m, want)
			}
			var waits, decisions, correct, active, provider []time.Duration
			for i, c := range cases {
				lead := fmt.Sprintf("lead_%02d", i)
				a, err := s.Lookup(ctx, trialTenant, lead)
				if err != nil {
					t.Fatal(err)
				}
				o := oracles[lead]
				o.FinishLate()
				posts, gets := int(o.posts.Load()), int(o.gets.Load())
				rows := o.Count(trialTenant, lead)
				checkCase(t, c.name, "relay", a.State, posts, gets, rows)
				steps := history[lead]
				if len(steps) != posts+gets {
					t.Fatalf("%s: %d steps for %d requests", lead, len(steps), posts+gets)
				}
				if len(steps) == 1 {
					continue
				}
				var wait, httpTime, other time.Duration
				for j := 1; j < len(steps); j++ {
					step := steps[j]
					wait += step.start.Sub(steps[j-1].end)
					httpTime += step.httpTime
					other += step.end.Sub(step.start) - step.httpTime
				}
				elapsed := steps[len(steps)-1].end.Sub(steps[0].end)
				if wait+httpTime+other != elapsed || wait < 0 || other < 0 {
					t.Fatal("invalid time accounting", lead)
				}
				waits = append(waits, wait)
				provider = append(provider, httpTime)
				active = append(active, other)
				decisions = append(decisions, elapsed)
				if a.State == "done" && rows == 1 {
					correct = append(correct, elapsed)
				}
				if *verboseTrace {
					t.Logf("lead=%s scenario=%s outcome=%s wait=%v http=%v other=%v elapsed=%v", lead, c.name, a.State, wait, httpTime, other, elapsed)
				}
			}
			if len(decisions) != 24 || len(correct) != 8 {
				t.Fatal(len(decisions), len(correct))
			}
			t.Logf("seed=%d workers=%d queue_duration=%v ledger=%+v", *seed, workers, duration, m)
			t.Logf("decisions=%s correct_recoveries=%s", distribution(decisions), distribution(correct))
			t.Logf("between_steps=%s provider_http=%s other_step_time=%s", distribution(waits), distribution(provider), distribution(active))
		})
	}
}
