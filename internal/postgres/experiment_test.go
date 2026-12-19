package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/chittranshsharma/Relay/internal/snapshot"
)

const trialTenant = "trial"

type totals struct {
	Actions, Posts, Lookups, Rows, Missing, Duplicates int
	ReportedDone, FalseDone, Uncertain, Review         int
}

// Count HTTP requests where they arrive, independently of durable attempts.
type oracle struct {
	*fakecrm.Server
	posts, gets atomic.Int32
}

func (o *oracle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		o.posts.Add(1)
	} else {
		o.gets.Add(1)
	}
	o.Server.ServeHTTP(w, r)
}

func prepareTrace(t *testing.T, ctx context.Context, s postgres.Store, cases []scenario, backfill bool) (crm.Client, map[string]*oracle, time.Time) {
	t.Helper()
	intake := httptest.NewServer(api.New(s))
	t.Cleanup(intake.Close)
	mux := http.NewServeMux()
	oracles := map[string]*oracle{}
	var export strings.Builder
	fmt.Fprintln(&export, trialTenant+",v1")
	for i, c := range cases {
		lead := fmt.Sprintf("lead_%02d", i)
		fmt.Fprintf(&export, "evt_%02d,%s\n", i, lead)
		o := &oracle{Server: fakecrm.New(c.faults...)}
		oracles[lead] = o
		mux.Handle("/create/"+trialTenant+"/"+lead+"/", o)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := crm.New(server.URL)
	started := time.Now()
	for i, c := range cases {
		for j := range c.webhooks {
			body := fmt.Sprintf(`{"event_id":"evt_%02d","lead_id":"lead_%02d"}`, i, i)
			req, err := http.NewRequestWithContext(ctx, "POST", intake.URL+"/v1/tenants/"+trialTenant+"/events", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := intake.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != []int{202, 200}[j] {
				t.Fatalf("intake %d returned %d", i, resp.StatusCode)
			}
		}
	}
	if backfill {
		source, err := snapshot.Read(strings.NewReader(export.String()))
		if err != nil {
			t.Fatal(err)
		}
		for page := 0; page < len(cases); page++ {
			p, err := relay.Backfill(ctx, s, trialTenant, source, 6)
			if err != nil {
				t.Fatal(err)
			}
			if p.Complete {
				break
			}
		}
	}
	return client, oracles, started
}

func runComparison(t *testing.T, strategy string, cases []scenario) totals {
	t.Helper()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client, oracles, started := prepareTrace(t, ctx, s, cases, strategy != "blind")
	intakeTime := time.Since(started)
	var sum totals
	var recovery, decisions []time.Duration
	var records []string
	for i, c := range cases {
		lead := fmt.Sprintf("lead_%02d", i)
		o := oracles[lead]
		state, ambiguous, elapsed := deliver(t, ctx, strategy, s, client, lead)
		// Release deferred commits only after the policy has stopped.
		o.FinishLate()
		rows := o.Count(trialTenant, lead)
		posts, gets := int(o.posts.Load()), int(o.gets.Load())
		sum.Posts += posts
		sum.Lookups += gets
		sum.Rows += rows
		sum.Duplicates += max(0, rows-1)
		if rows == 0 {
			sum.Missing++
		}
		if ambiguous {
			decisions = append(decisions, elapsed)
			if state == "done" && rows == 1 {
				recovery = append(recovery, elapsed)
			}
		}
		switch state {
		case "done":
			sum.ReportedDone++
			if rows != 1 {
				sum.FalseDone++
			}
		case "review":
			sum.Review++
		case "uncertain":
			sum.Uncertain++
		case "missing":
		default:
			t.Fatalf("%s unexpected outcome %s", lead, state)
		}
		checkCase(t, c.name, strategy, state, posts, gets, rows)
		if *verboseTrace {
			records = append(records, fmt.Sprintf("seed=%d strategy=%s lead=%s scenario=%s webhooks=%d posts=%d gets=%d ambiguous=%t outcome=%s rows=%d decision_us=%d",
				*seed, strategy, lead, c.name, c.webhooks, posts, gets, ambiguous, state, rows, elapsed.Microseconds()))
		}
	}
	duration := time.Since(started)
	for _, line := range records {
		t.Log(line)
	}
	m, err := s.Stats(ctx, trialTenant)
	if err != nil {
		t.Fatal(err)
	}
	sum.Actions = int(m.Actions)
	if m.OpenSnapshots != 0 || m.Events != m.Actions {
		t.Fatal("incomplete snapshot or duplicate input", m)
	}
	t.Logf("ambiguous_first=%d/%d missing=%d/%d duplicate_rows=%d false_done=%d/%d", len(decisions), sum.Actions, sum.Missing, len(cases), sum.Duplicates, sum.FalseDone, sum.ReportedDone)
	t.Logf("seed=%d strategy=%s expected=%d workers=1 %+v", *seed, strategy, len(cases), sum)
	t.Logf("ledger=%+v", m)
	t.Logf("duration=%v intake_and_backfill=%v decisions=%s correct_recoveries=%s", duration, intakeTime, distribution(decisions), distribution(recovery))
	if len(decisions) != 6*copies {
		t.Fatal("unexpected ambiguous first sends", len(decisions))
	}
	if strategy != "relay" && (len(recovery) != copies || m.Uncertain != 6*copies || m.Attempts != m.Actions) {
		t.Fatal("unexpected blind outcomes")
	}
	if strategy == "relay" && (m.Attempts != int64(sum.Posts) || m.Done != int64(sum.ReportedDone) ||
		m.Review != int64(sum.Review) || m.SecondAttempts != 2*copies || m.LookupDone != copies ||
		m.Unavailable != copies || m.Events != int64(len(cases)) || len(recovery) != 2*copies) {
		t.Fatal("relay outcomes disagree with trace or ledger")
	}
	return sum
}

// Time from observing an uncertain first result to the policy's final
// response. The blind policy calls a successful retry done without checking
// the match count. Never write that assumption into the real ledger.
func deliver(t *testing.T, ctx context.Context, strategy string, s postgres.Store, client crm.Client, lead string) (string, bool, time.Duration) {
	t.Helper()
	w := relay.Worker{Ledger: s, Provider: client}
	if err := w.Send(ctx, trialTenant, lead); err != nil {
		t.Fatal(err)
	}
	a, err := s.Lookup(ctx, trialTenant, lead)
	if errors.Is(err, relay.ErrNotFound) {
		return "missing", false, 0
	}
	if err != nil {
		t.Fatal(err)
	}
	if a.State != "uncertain" {
		return a.State, false, 0
	}
	start := time.Now()
	if strategy != "relay" {
		_, err := client.Create(ctx, relay.Attempt{Tenant: trialTenant, Lead: lead, Token: "blind"})
		if err != nil {
			return "uncertain", true, time.Since(start)
		}
		return "done", true, time.Since(start)
	}
	restart := relay.Worker{Ledger: s, Provider: client}
	for pass := range 2 {
		if err = restart.Recover(ctx, trialTenant, lead); err != nil {
			t.Fatal(err)
		}
		a, err = s.Lookup(ctx, trialTenant, lead)
		if err != nil {
			t.Fatal(err)
		}
		if a.State != "ready" || pass == 1 {
			break
		}
		if err = restart.Send(ctx, trialTenant, lead); err != nil {
			t.Fatal(err)
		}
		a, err = s.Lookup(ctx, trialTenant, lead)
		if err != nil {
			t.Fatal(err)
		}
		if a.State != "uncertain" {
			break
		}
	}
	return a.State, true, time.Since(start)
}

// sortedP95 returns nearest rank for a non-empty sorted sample.
func sortedP95(samples []time.Duration) time.Duration {
	return samples[(95*len(samples)-1)/100]
}

func distribution(samples []time.Duration) string {
	if len(samples) == 0 {
		return "n=0"
	}
	slices.Sort(samples)
	zeros := 0
	for _, v := range samples {
		if v == 0 {
			zeros++
		}
	}
	return fmt.Sprintf("n=%d,zero=%d,p50=%v,p95=%v", len(samples), zeros, samples[(len(samples)-1)/2], sortedP95(samples))
}
