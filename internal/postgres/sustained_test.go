package postgres_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/postgres"
)

// Observe only uncertain-to-uncertain lease transfers in the private schema.
// A failed claim rolls its observation back. Both timestamps use the DB clock.
const observeTakeovers = `
CREATE TABLE lookup_waits (
 tenant_id text NOT NULL, lead_id text NOT NULL, lease_id uuid NOT NULL,
 due timestamptz NOT NULL, taken timestamptz NOT NULL,
 PRIMARY KEY (tenant_id,lead_id,lease_id)
);
CREATE FUNCTION observe_lookup() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO lookup_waits VALUES (OLD.tenant_id, OLD.lead_id, NEW.lease_id, OLD.available_at, clock_timestamp());
 RETURN NEW;
END $$;
CREATE TRIGGER takeovers AFTER UPDATE OF lease_id ON lead_actions
 FOR EACH ROW WHEN (OLD.state='uncertain' AND NEW.state='uncertain'
   AND OLD.lease_id IS NOT NULL AND NEW.lease_id IS NOT NULL AND OLD.lease_id<>NEW.lease_id)
 EXECUTE FUNCTION observe_lookup();`

type lookupWait struct{ due, taken time.Time }

func peakOverdue(waits []lookupWait) int {
	peak := 0
	for _, event := range waits {
		count := 0
		for _, w := range waits {
			if !w.due.After(event.due) && w.taken.After(event.due) {
				count++
			}
		}
		peak = max(peak, count)
	}
	return peak
}

func TestOverdueAccounting(t *testing.T) {
	start := time.Now()
	at := func(i int) time.Time { return start.Add(time.Duration(i) * time.Millisecond) }
	waits := []lookupWait{{at(0), at(5)}, {at(2), at(6)}, {at(4), at(4)}, {at(5), at(7)}}
	if peakOverdue(waits) != 2 || peakOverdue(nil) != 0 {
		t.Fatal("expected two overlapping waits, excluding exact deadlines")
	}
}

func reportLookups(t *testing.T, ctx context.Context, s postgres.Store, leads map[string]*arrival) recoverySample {
	t.Helper()
	rows, err := s.Pool.Query(ctx, `SELECT lead_id,due,taken,
        (SELECT min(created_at) FROM lead_actions WHERE tenant_id=$1)
        FROM lookup_waits WHERE tenant_id=$1 ORDER BY due,lead_id`, trialTenant)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var waits []lookupWait
	var delays []time.Duration
	// Group by eligibility rather than completion so a delayed claim stays
	// attributed to the window in which recovery became due.
	var windows [5][]time.Duration
	over50, over1000 := 0, 0
	for rows.Next() {
		var id string
		var w lookupWait
		var origin time.Time
		if err = rows.Scan(&id, &w.due, &w.taken, &origin); err != nil {
			t.Fatal(err)
		}
		if seen[id] || leads[id] == nil || leads[id].fault == "" || w.taken.Before(w.due) {
			t.Fatalf("unexpected takeover for %s", id)
		}
		seen[id] = true
		waits = append(waits, w)
		d := w.taken.Sub(w.due)
		delays = append(delays, d)
		if w.due.Before(origin) {
			t.Fatal("deadline before first intake")
		}
		bucket := min(4, int(w.due.Sub(origin)/(5*time.Second)))
		windows[bucket] = append(windows[bucket], d)
		if d > 50*time.Millisecond {
			over50++
		}
		if d > time.Second {
			over1000++
		}
	}
	if rows.Err() != nil || len(waits) != len(leads)/4 {
		t.Fatal(len(waits), rows.Err())
	}
	for i, samples := range windows {
		if len(samples) > 0 {
			t.Logf("due_window=%s lag=%s", []string{"0-5s", "5-10s", "10-15s", "15-20s", "20s+"}[i], distribution(samples))
		}
	}
	t.Logf("lookup_overdue=%s max=%s over_50ms=%d over_1s=%d peak_overdue=%d", distribution(delays), slices.Max(delays), over50, over1000, peakOverdue(waits))
	return recoverySample{n: len(delays), late: over1000, p95: sortedP95(delays)}
}

func TestSustainedArrivals(t *testing.T) {
	if testing.Short() {
		t.Skip("requires twenty seconds of arrivals plus drain per trial")
	}
	for _, n := range []int{1, 2} {
		t.Run(fmt.Sprintf("workers_%d", n), func(t *testing.T) {
			runArrivalTrial(t, 400, 20, n, true)
		})
	}
}
