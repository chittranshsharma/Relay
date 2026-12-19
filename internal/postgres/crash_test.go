package postgres_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Test-only barrier at entry to Create, before any provider traffic.
type pausedProvider struct{ crm.Client }

func (p pausedProvider) Create(ctx context.Context, a relay.Attempt) (relay.Evidence, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", os.Getenv("RELAY_TEST_BARRIER"), nil)
	if err != nil {
		return relay.Evidence{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return relay.Evidence{}, err
	}
	res.Body.Close()
	return p.Client.Create(ctx, a)
}

func childStore(t *testing.T, schema string) postgres.Store {
	t.Helper()
	if !strings.HasPrefix(schema, "test_relay_") || !relay.ValidID(schema) {
		t.Fatal("invalid test schema")
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("RELAY_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test URL")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return postgres.Store{Pool: pool}
}

func TestWorkerCrash(t *testing.T) {
	if schema := os.Getenv("RELAY_TEST_CHILD_SCHEMA"); schema != "" {
		s := childStore(t, schema)
		client := crm.New(os.Getenv("RELAY_TEST_CRM"))
		w := relay.Worker{Ledger: s, Provider: client}
		if os.Getenv("RELAY_TEST_BARRIER") != "" {
			w.Provider = pausedProvider{client}
		}
		_, _, err := w.Step(t.Context(), "a")
		t.Fatalf("worker returned before kill: %v", err)
	}
	for _, tc := range []struct {
		name, state string
		rows        int
	}{
		{"pre_send", "review", 0}, {"post_commit", "done", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			enqueue(t, s, "a", "l")
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			reached := make(chan string, 2)
			pause := func(r *http.Request) {
				select {
				case reached <- r.URL.Path:
				case <-ctx.Done():
				}
				select {
				case <-r.Context().Done():
				case <-ctx.Done():
				}
			}
			barrier := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { pause(r) }))
			defer barrier.Close()
			fake := fakecrm.New()
			var posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" && posts.Add(1) == 1 {
					// Buffer the entire reply. The fake has committed and released its lock.
					fake.ServeHTTP(httptest.NewRecorder(), r)
					pause(r)
					return
				}
				fake.ServeHTTP(w, r)
			}))
			defer server.Close()
			defer cancel()
			gate := ""
			if tc.rows == 0 {
				gate = barrier.URL + "/before"
			}
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkerCrash$")
			cmd.Env = append(os.Environ(),
				"RELAY_TEST_CHILD_SCHEMA="+s.Pool.Config().ConnConfig.RuntimeParams["search_path"],
				"RELAY_TEST_CRM="+server.URL, "RELAY_TEST_BARRIER="+gate)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			var path string
			select {
			case path = <-reached:
			case err := <-exited:
				t.Fatalf("worker exited early: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			var exit *exec.ExitError
			if err := <-exited; !errors.As(err, &exit) || ctx.Err() != nil {
				t.Fatal("expected forced exit", err)
			}
			restart := relay.Worker{Ledger: s, Provider: crm.New(server.URL)}
			if _, ok, err := restart.Step(ctx, "a"); err != nil || ok {
				t.Fatal("live lease reclaimed", err)
			}
			var token string
			err := s.Pool.QueryRow(ctx, `SELECT token::text FROM delivery_attempts JOIN lead_actions USING(tenant_id,lead_id,attempt_no)
 WHERE tenant_id='a' AND lead_id='l' AND attempt_no=1 AND outcome='uncertain' AND state='uncertain' AND lease_id IS NOT NULL`).Scan(&token)
			if err != nil || fake.Count("a", "l") != tc.rows {
				t.Fatal("missing intent or wrong effect count", err)
			}
			if (tc.rows == 0 && path != "/before") || (tc.rows == 1 && path != "/create/a/l/"+token) {
				t.Fatal(path)
			}
			expire(t, s, "a", "l")
			for i := range 2 {
				if _, worked, err := restart.Step(ctx, "a"); err != nil || worked != (i == 0) {
					t.Fatal(worked, err)
				}
				if err = restart.Recover(ctx, "a", "l"); err != nil {
					t.Fatal(err)
				}
				if err = restart.Send(ctx, "a", "l"); err != nil {
					t.Fatal(err)
				}
			}
			action, err := s.Lookup(ctx, "a", "l")
			if err != nil || action.State != tc.state || int(posts.Load()) != tc.rows || fake.Count("a", "l") != tc.rows {
				t.Fatal(action, posts.Load(), fake.Count("a", "l"), err)
			}
			t.Logf("killed worker, restarted: state=%s POSTs=%d CRM rows=%d", action.State, posts.Load(), fake.Count("a", "l"))
		})
	}
}
