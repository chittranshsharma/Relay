package postgres_test

import (
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/fakecrm"
)

func TestBacklogAccounting(t *testing.T) {
	base := time.Now()
	at := func(n int) time.Time { return base.Add(time.Duration(n) * time.Second) }
	// A claim and a new receipt at the same instant are a single observation.
	leads := map[string]*arrival{
		"first":   {accepted: at(0), claimed: at(1), finished: at(6)},
		"second":  {accepted: at(1), claimed: at(4), finished: at(5)},
		"third":   {accepted: at(2), claimed: at(5), finished: at(7)},
		"instant": {accepted: at(3), claimed: at(3), finished: at(4)},
	}
	got := backlog(leads, at(3))
	if got != (depth{waiting: 2, unfinished: 4}) {
		t.Fatal(got)
	}
	if got = backlog(leads, at(5)); got != (depth{unfinished: 2}) {
		t.Fatal(got)
	}
	if got = backlog(leads, at(7)); got != (depth{}) {
		t.Fatal(got)
	}
	if peak := peakDepth(leads); peak != (depth{waiting: 2, unfinished: 4}) {
		t.Fatal(peak)
	}
}

type depth struct{ waiting, unfinished int }

// Count half-open intervals. Both counts can only rise at intake commits.
func backlog(leads map[string]*arrival, at time.Time) depth {
	var d depth
	for _, a := range leads {
		if a.accepted.After(at) {
			continue
		}
		if a.claimed.After(at) {
			d.waiting++
		}
		if a.finished.After(at) {
			d.unfinished++
		}
	}
	return d
}

func peakDepth(leads map[string]*arrival) depth {
	var peak depth
	for _, a := range leads {
		d := backlog(leads, a.accepted)
		peak.waiting = max(peak.waiting, d.waiting)
		peak.unfinished = max(peak.unfinished, d.unfinished)
	}
	return peak
}

func reportArrivals(t *testing.T, leads map[string]*arrival, start time.Time, rate, workers int, profile latencyProfile) {
	t.Helper()
	var dispatch, queue, elapsed, lost, absent, httpTimes []time.Duration
	var httpTotal time.Duration
	var first, last, end time.Time
	var posts, gets, rows int
	for id, a := range leads {
		if a.scheduled.IsZero() || a.sent.Before(a.scheduled) || a.accepted.Before(a.sent) ||
			a.claimed.Before(a.accepted) || a.firstEnd.Before(a.claimed) || a.finished.Before(a.firstEnd) {
			t.Fatalf("missing or unordered timestamps for %s: %+v", id, a)
		}
		if first.IsZero() || a.accepted.Before(first) {
			first = a.accepted
		}
		if a.accepted.After(last) {
			last = a.accepted
		}
		if a.finished.After(end) {
			end = a.finished
		}
		dispatch = append(dispatch, a.sent.Sub(a.scheduled))
		queue = append(queue, a.claimed.Sub(a.accepted))
		elapsed = append(elapsed, a.finished.Sub(a.accepted))
		n := a.observer.Count(trialTenant, id)
		p, g := int(a.observer.posts.Load()), int(a.observer.gets.Load())
		rows += n
		if len(a.httpTimes) != p+g {
			t.Fatal("missing HTTP timings", id)
		}
		for _, d := range a.httpTimes {
			httpTotal += d
		}
		httpTimes = append(httpTimes, a.httpTimes...)
		posts += p
		gets += g
		recovery := a.finished.Sub(a.firstEnd)
		wantP, wantG := 1, 0
		switch a.fault {
		case fakecrm.Drop:
			lost = append(lost, recovery)
			wantG = 1
		case fakecrm.Absent:
			absent = append(absent, recovery)
			wantP, wantG = 2, 1
		}
		if n != 1 || p != wantP || g != wantG {
			t.Fatalf("%s: rows=%d posts=%d gets=%d", id, n, p, g)
		}
	}
	n := len(leads)
	if len(lost) != n/8 || len(absent) != n/8 || len(queue) != n ||
		rows != n || posts != n+n/8 || gets != n/4 || backlog(leads, end) != (depth{}) {
		t.Fatal("incomplete drain")
	}
	t.Logf("seed=%d target=%d/s accepted=%.2f/s profile=%s mean_delay=%s workers=%d rows=%d posts=%d gets=%d",
		*seed, rate, float64(len(leads)-1)/last.Sub(first).Seconds(), profile.name, profile.mean, workers, rows, posts, gets)
	t.Logf("http_mean=%v http_times=%s", httpTotal/time.Duration(len(httpTimes)), distribution(httpTimes))
	for _, pct := range []int{25, 50, 75, 100} {
		at := first.Add(last.Sub(first) * time.Duration(pct) / 100)
		t.Logf("accepted_window=%d%% %+v", pct, backlog(leads, at))
	}
	t.Logf("peak=%+v last_accept=%v after_last=%v total=%v", peakDepth(leads), last.Sub(start), end.Sub(last), end.Sub(start))
	t.Logf("dispatch_lag=%s first_claim_delay=%s intake_to_done=%s", distribution(dispatch), distribution(queue), distribution(elapsed))
	t.Logf("after_ambiguity lost=%s absent=%s", distribution(lost), distribution(absent))
}
