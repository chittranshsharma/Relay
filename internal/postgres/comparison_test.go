package postgres_test

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/fakecrm"
)

var seed = flag.Uint64("relay.seed", 42, "seed for TestSeededComparison")
var verboseTrace = flag.Bool("relay.trace", false, "log one record per synthetic lead")

// Four copies of each scenario. Randomize allocation to lead IDs, never
// consume a shared fault stream that a retry could shift for later leads.
const copies = 4

type scenario struct {
	name     string
	webhooks int
	faults   []fakecrm.Fault
}

func trace(seed uint64) []scenario {
	var cases []scenario
	for range copies {
		cases = append(cases,
			scenario{"clean", 1, nil}, scenario{"duplicate", 2, nil}, scenario{"missing", 0, nil},
			scenario{"lost", 1, []fakecrm.Fault{fakecrm.Drop}},
			scenario{"absent", 1, []fakecrm.Fault{fakecrm.Absent}},
			scenario{"lagging", 1, []fakecrm.Fault{fakecrm.Lagging}},
			scenario{"unavailable", 1, []fakecrm.Fault{fakecrm.Unavailable}},
			scenario{"late", 1, []fakecrm.Fault{fakecrm.Late}},
			scenario{"exhausted", 1, []fakecrm.Fault{fakecrm.Absent, fakecrm.Absent}},
		)
	}
	rng := rand.New(rand.NewPCG(seed, 1))
	rng.Shuffle(len(cases), func(i, j int) { cases[i], cases[j] = cases[j], cases[i] })
	return cases
}

func traceID(cases []scenario) string {
	h := sha256.New()
	for i, c := range cases {
		fmt.Fprintf(h, "%d:%s:%d:%v\n", i, c.name, c.webhooks, c.faults)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestTraceSeed(t *testing.T) {
	const golden = "e639eaf26b874c4c4836f127a18544a0054d3df537690b9aa71787a1a4f1c42a"
	if traceID(trace(42)) != golden || traceID(trace(43)) == golden {
		t.Fatal("seed did not reproduce or vary the trace")
	}
}

func TestSeededComparison(t *testing.T) {
	cases := trace(*seed)
	t.Logf("seed=%d trace_sha256=%s", *seed, traceID(cases))
	for _, tc := range []struct {
		name string
		want totals
	}{
		{"blind", totals{Actions: 32, Posts: 56, Rows: 44, Missing: 8, Duplicates: 16, ReportedDone: 28, FalseDone: 16, Uncertain: 4}},
		{"blind_backfill", totals{Actions: 36, Posts: 60, Rows: 48, Missing: 4, Duplicates: 16, ReportedDone: 32, FalseDone: 16, Uncertain: 4}},
		{"relay", totals{Actions: 36, Posts: 44, Lookups: 28, Rows: 32, Missing: 4, ReportedDone: 20, Review: 16}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runComparison(t, tc.name, cases)
			if got != tc.want {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}

// Independent per-scenario assertions catch offsetting errors hidden by totals.
func checkCase(t *testing.T, name, strategy, state string, posts, gets, rows int) {
	t.Helper()
	type result struct {
		state             string
		posts, gets, rows int
	}
	want := result{"done", 1, 0, 1}
	if strategy != "relay" {
		switch name {
		case "missing":
			if strategy == "blind" {
				want = result{"missing", 0, 0, 0}
			}
		case "lost", "lagging", "unavailable", "late":
			want = result{"done", 2, 0, 2}
		case "absent":
			want = result{"done", 2, 0, 1}
		case "exhausted":
			want = result{"uncertain", 2, 0, 0}
		}
	} else {
		switch name {
		case "lost":
			want = result{"done", 1, 1, 1}
		case "lagging", "unavailable", "late":
			want = result{"review", 1, 1, 1}
		case "absent":
			want = result{"done", 2, 1, 1}
		case "exhausted":
			want = result{"review", 2, 2, 0}
		}
	}
	if got := (result{state, posts, gets, rows}); got != want {
		t.Fatalf("%s %s got %+v want %+v", strategy, name, got, want)
	}
}

func TestDistribution(t *testing.T) {
	if distribution(nil) != "n=0" {
		t.Fatal("empty sample")
	}
	if got := distribution([]time.Duration{20, 0, 10, 0}); got != "n=4,zero=2,p50=0s,p95=20ns" {
		t.Fatal(got)
	}
}
