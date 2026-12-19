package postgres_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/relay"
)

func submit(t *testing.T, server *httptest.Server, tenant string, want int, state string) {
	t.Helper()
	client := server.Client()
	client.Timeout = 5 * time.Second
	res, err := client.Post(server.URL+"/v1/tenants/"+tenant+"/events", "application/json", strings.NewReader(`{"event_id":"evt_501","lead_id":"lead_42"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var receipt relay.Receipt
	if err = json.NewDecoder(res.Body).Decode(&receipt); err != nil || res.StatusCode != want || receipt.State != state || receipt.NewAction != (want == 202) || receipt.NewEvent != (want == 202) {
		t.Fatal(err, res.StatusCode, receipt)
	}
}

func TestLostReply(t *testing.T) {
	for _, blind := range []bool{true, false} {
		name := "verified"
		if blind {
			name = "blind"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			s := testStore(t)
			intake := httptest.NewServer(api.New(s))
			defer intake.Close()
			submit(t, intake, "demo", 202, "ready")
			submit(t, intake, "demo", 200, "ready")
			fake := fakecrm.New(fakecrm.Drop)
			server := httptest.NewServer(fake)
			defer server.Close()
			restart := func() relay.Worker { return relay.Worker{Ledger: s, Provider: crm.New(server.URL)} }
			w := restart()
			if err := w.Send(ctx, "demo", "lead_42"); err != nil {
				t.Fatal(err)
			}
			a, err := s.Lookup(ctx, "demo", "lead_42")
			if err != nil || a.State != "uncertain" || fake.Count("demo", "lead_42") != 1 {
				t.Fatal(err, a)
			}
			submit(t, intake, "demo", 200, "uncertain")
			want := 1
			if blind {
				want = 2
				_, err = crm.New(server.URL).Create(ctx, relay.Attempt{Tenant: "demo", Lead: "lead_42", Token: "blind"})
				if err != nil {
					t.Fatal(err)
				}
			} else {
				for range 2 {
					if err = restart().Recover(ctx, "demo", "lead_42"); err != nil {
						t.Fatal(err)
					}
				}
				submit(t, intake, "demo", 200, "done")
				var proof bool
				err = s.Pool.QueryRow(ctx, `SELECT outcome='done' AND evidence_source='lookup'
 AND authoritative AND settled AND matches=1 AND resolved_at IS NOT NULL
 FROM delivery_attempts WHERE tenant_id='demo' AND lead_id='lead_42' AND attempt_no=1`).Scan(&proof)
				if err != nil || !proof {
					t.Fatal("missing persisted evidence", err)
				}
				if err = restart().Send(ctx, "demo", "lead_42"); err != nil {
					t.Fatal(err)
				}
			}
			var actions, attempts int
			var state string
			err = s.Pool.QueryRow(ctx, `SELECT count(*),min(state),(SELECT count(*) FROM delivery_attempts) FROM lead_actions`).Scan(&actions, &state, &attempts)
			rows := fake.Count("demo", "lead_42")
			t.Logf("actions=%d ledger attempts=%d state=%s CRM rows=%d", actions, attempts, state, rows)
			if err != nil || actions != 1 || attempts != 1 || rows != want {
				t.Fatal(err, actions, attempts, rows)
			}
		})
	}
}

func TestRecoveryEvidence(t *testing.T) {
	for _, tc := range []struct {
		name           string
		faults         []fakecrm.Fault
		state          string
		rows, attempts int
	}{
		{"ack", nil, "done", 1, 1},
		{"absence", []fakecrm.Fault{fakecrm.Absent}, "done", 1, 2},
		{"exhausted", []fakecrm.Fault{fakecrm.Absent, fakecrm.Absent}, "review", 0, 2},
		{"lagging", []fakecrm.Fault{fakecrm.Lagging}, "review", 1, 1},
		{"unavailable", []fakecrm.Fault{fakecrm.Unavailable}, "review", 1, 1},
		{"late", []fakecrm.Fault{fakecrm.Late}, "review", 1, 1},
		{"multiple", []fakecrm.Fault{fakecrm.Drop}, "review", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			fake := fakecrm.New(tc.faults...)
			server := httptest.NewServer(fake)
			defer server.Close()
			client := crm.New(server.URL)
			w := relay.Worker{Ledger: s, Provider: client}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check := func(state string) {
				t.Helper()
				a, err := s.Lookup(ctx, "a", "l")
				must(err)
				if a.State != state {
					t.Fatal(a, state)
				}
			}
			for _, tenant := range []string{"a", "b"} {
				_, err := s.Accept(ctx, relay.Event{TenantID: tenant, EventID: "e", LeadID: "l"})
				must(err)
			}
			must(w.Send(ctx, "a", "l"))
			if tc.name == "ack" {
				check("done")
			} else {
				check("uncertain")
			}
			old, _, err := s.Pending(ctx, "a", "l")
			must(err)
			if tc.name == "multiple" {
				_, err = client.Create(ctx, relay.Attempt{Tenant: "a", Lead: "l", Token: "extra"})
				must(err)
			}
			must(w.Send(ctx, "a", "l"))
			must(w.Recover(ctx, "a", "l"))
			if tc.name == "late" {
				check("review")
				if fake.Count("a", "l") != 0 {
					t.Fatal("early commit")
				}
				fake.FinishLate()
			}
			if tc.attempts == 2 {
				check("ready")
				if fake.Count("a", "l") != 0 {
					t.Fatal("unexpected effect")
				}
				must(w.Send(ctx, "a", "l"))
				if err = s.Resolve(ctx, old, relay.Resolution{Decision: relay.Review, Source: "unavailable"}); err == nil {
					t.Fatal("stale resolution accepted")
				}
			}
			must(w.Recover(ctx, "a", "l"))
			must(w.Send(ctx, "a", "l"))
			check(tc.state)
			must(w.Send(ctx, "b", "l"))
			b, err := s.Lookup(ctx, "b", "l")
			must(err)
			if b.State != "done" || fake.Count("b", "l") != 1 || fake.Count("a", "l") != tc.rows {
				t.Fatal(b, fake.Count("a", "l"))
			}
			var n int
			must(s.Pool.QueryRow(ctx, `SELECT count(*) FROM delivery_attempts WHERE tenant_id='a' AND lead_id='l' AND resolved_at IS NOT NULL`).Scan(&n))
			if n != tc.attempts {
				t.Fatal(n)
			}
		})
	}
}

// Observe the claim through a separate connection while the request is live.
// NOWAIT catches locks accidentally held across the HTTP boundary.
func TestCommittedIntentAndFencing(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err := s.Accept(ctx, relay.Event{TenantID: "a", LeadID: "l", EventID: "e"})
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		err := s.Pool.QueryRow(ctx, `SELECT token::text FROM delivery_attempts JOIN lead_actions USING(tenant_id,lead_id,attempt_no)
 WHERE tenant_id='a' AND lead_id='l' AND state='uncertain' AND outcome='uncertain' FOR UPDATE NOWAIT`).Scan(&token)
		if err != nil || r.URL.Path != "/create/a/l/"+token {
			t.Error(err, r.URL.Path)
		}
		select {
		case observed <- struct{}{}:
		default:
			t.Error("unexpected second send")
		}
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	worker := relay.Worker{Ledger: s, Provider: crm.New(server.URL)}
	if err = worker.Send(ctx, "a", "l"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-observed:
	case <-ctx.Done():
		t.Fatal("provider never observed request")
	}
	a, ok, err := s.Pending(ctx, "a", "l")
	if !ok || err != nil {
		t.Fatal(a, err)
	}
	stale := a
	stale.Token = "00000000-0000-0000-0000-000000000000"
	review := relay.Resolution{Decision: relay.Review, Source: "unavailable"}
	if s.Resolve(ctx, stale, review) == nil {
		t.Fatal("wrong token accepted")
	}
	if err = s.Resolve(ctx, a, review); err != nil {
		t.Fatal(err)
	}
	success := relay.Resolution{Decision: relay.Done, Source: "create", Evidence: relay.Evidence{Authoritative: true, Settled: true, Matches: 1}}
	if s.Resolve(ctx, a, success) == nil {
		t.Fatal("late success accepted")
	}
	action, err := s.Lookup(ctx, "a", "l")
	if err != nil || action.State != "review" {
		t.Fatal(action, err)
	}
}
