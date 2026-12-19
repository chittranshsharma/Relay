package postgres_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Create a private random schema. Never truncate shared tables or run against
// the application URL implicitly.
func emptyStore(t *testing.T) postgres.Store {
	t.Helper()
	url := os.Getenv("RELAY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set RELAY_TEST_DATABASE_URL to enable PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal("invalid test connection configuration")
	}
	t.Cleanup(admin.Close)
	var buf [12]byte
	if _, err = rand.Read(buf[:]); err != nil {
		t.Fatal(err)
	}
	schema := "test_relay_" + hex.EncodeToString(buf[:])
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		drop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(drop, "DROP SCHEMA "+ident+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg := admin.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := postgres.Store{Pool: pool}
	if s.Ready(ctx) == nil {
		t.Fatal("unmigrated schema looked ready")
	}
	return s
}

func testStore(t *testing.T) postgres.Store {
	t.Helper()
	s := emptyStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var err error
	for range 2 {
		if err = s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPostgresIntake(t *testing.T) {
	s := testStore(t)
	h := api.New(s)
	post := func(tenant, event, lead string) (int, relay.Receipt) {
		body := fmt.Sprintf(`{"event_id":%q,"lead_id":%q}`, event, lead)
		r := httptest.NewRequest("POST", "/v1/tenants/"+tenant+"/events", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var result relay.Receipt
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Error(err)
		}
		return w.Code, result
	}
	const n = 32
	codes := make(chan int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			<-start
			code, r := post("alpha", "one", "lead1")
			if r.State != "ready" || r.TenantID != "alpha" || r.LeadID != "lead1" || r.NewAction != (code == 202) || r.NewEvent != r.NewAction {
				t.Errorf("unexpected receipt %d %+v", code, r)
			}
			codes <- code
		})
	}
	close(start)
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[202] != 1 || counts[200] != n-1 {
		t.Fatalf("concurrent intake: %v", counts)
	}
	if code, r := post("alpha", "two", "lead1"); code != 200 || !r.NewEvent || r.NewAction {
		t.Fatal(code, r)
	}
	if code, _ := post("alpha", "one", "other"); code != 409 {
		t.Fatal(code)
	}
	if code, r := post("beta", "one", "lead1"); code != 202 || !r.NewEvent || !r.NewAction {
		t.Fatal(code, r)
	}
	for path, want := range map[string]int{
		"/v1/tenants/alpha/leads/lead1": 200,
		"/v1/tenants/alpha/leads/other": 404,
		"/v1/tenants/gamma/leads/lead1": 404,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s got %d", path, w.Code)
		}
	}
	var events, actions int
	if err := s.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM source_events),
        (SELECT count(*) FROM lead_actions)`).Scan(&events, &actions); err != nil {
		t.Fatal(err)
	}
	if events != 3 || actions != 2 {
		t.Fatal(events, actions)
	}
}

func TestPostgresRejectsEditedMigration(t *testing.T) {
	s := testStore(t)
	if _, err := s.Pool.Exec(t.Context(), "UPDATE relay_migrations SET sha256='modified' WHERE version=1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(t.Context()); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum failure, got %v", err)
	}
}

func TestPostgresOverHTTP(t *testing.T) {
	s := testStore(t)
	server := httptest.NewServer(api.New(s))
	defer server.Close()
	client := server.Client()
	client.Timeout = 8 * time.Second
	input, err := os.ReadFile("../../examples/event.json")
	if err != nil {
		t.Fatal(err)
	}
	base := server.URL + "/v1/tenants/demo"
	for _, want := range []int{http.StatusAccepted, http.StatusOK} {
		resp, err := client.Post(base+"/events", "application/json", strings.NewReader(string(input)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("POST got %d, want %d", resp.StatusCode, want)
		}
	}
	resp, err := client.Get(base + "/leads/lead_42")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var a relay.Action
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || a.TenantID != "demo" || a.LeadID != "lead_42" || a.State != "ready" {
		t.Fatalf("GET returned %d %+v", resp.StatusCode, a)
	}
}

func TestUpgrade(t *testing.T) {
	s := emptyStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	applyBaseline(t, s, 1)
	var err error
	e := relay.Event{TenantID: "a", LeadID: "l", EventID: "e"}
	if _, err = s.Accept(ctx, e); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a, ok, err := s.Claim(ctx, "a", "l")
	if err != nil || !ok || a.Number != 1 {
		t.Fatal(a, ok, err)
	}
	if r, err := s.Accept(ctx, e); err != nil || r.State != "uncertain" || r.NewEvent || r.NewAction {
		t.Fatal(r, err)
	}
	e.LeadID = "other"
	if _, err = s.Accept(ctx, e); err != relay.ErrConflict {
		t.Fatal(err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE relay_migrations SET sha256='modified' WHERE version=2"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "002 checksum") {
		t.Fatal(err)
	}
}

func applyBaseline(t *testing.T, s postgres.Store, versions int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := s.Pool.Exec(ctx, `CREATE TABLE relay_migrations(version int PRIMARY KEY,sha256 text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"001_intake.sql", "002_delivery.sql", "003_queue.sql", "004_snapshots.sql"}[:versions] {
		sql, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Pool.Exec(ctx, `INSERT INTO relay_migrations(version,sha256) VALUES($1,$2)`, i+1, fmt.Sprintf("%x", sha256.Sum256(sql))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQueueUpgrade(t *testing.T) {
	s := emptyStore(t)
	applyBaseline(t, s, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	enqueue(t, s, "a", "l")
	var token string
	err := s.Pool.QueryRow(ctx, `WITH claimed AS (
 UPDATE lead_actions SET state='uncertain',attempt_no=1 WHERE tenant_id='a' AND lead_id='l'
 RETURNING tenant_id,lead_id,attempt_no)
 INSERT INTO delivery_attempts(tenant_id,lead_id,attempt_no) SELECT * FROM claimed RETURNING token::text`).Scan(&token)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a, ok, err := s.Take(ctx, "a")
	if err != nil || !ok || !a.Recover || a.Token != token || a.Number != 1 {
		t.Fatal(a, ok, err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE relay_migrations SET sha256='modified' WHERE version=3"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "003 checksum") {
		t.Fatal(err)
	}
}
