package postgres_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
)

const (
	arrivalCount = 120
	serviceDelay = 50 * time.Millisecond
)

// A lead can move between workers. Lock its step timestamps until workers join.
// Intake, producer and worker observations are
// read together only after the worker and all HTTP handlers have finished.
type arrival struct {
	steps                       sync.Mutex
	httpTimes                   []time.Duration
	delays                      [3]time.Duration // initial create, lookup, retry
	fault                       fakecrm.Fault
	observer                    *oracle
	scheduled, sent, accepted   time.Time
	claimed, firstEnd, finished time.Time
}

type observedStore struct {
	postgres.Store
	leads map[string]*arrival
	wake  chan struct{}
}

func (s observedStore) Accept(ctx context.Context, e relay.Event) (relay.Receipt, error) {
	r, err := s.Store.Accept(ctx, e)
	if err == nil && r.NewAction {
		s.leads[e.LeadID].accepted = time.Now()
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return r, err
}

func (s observedStore) Take(ctx context.Context, tenant string) (relay.Attempt, bool, error) {
	a, ok, err := s.Store.Take(ctx, tenant)
	if err == nil && ok && !a.Recover && a.Number == 1 {
		s.leads[a.Lead].claimed = time.Now()
	}
	return a, ok, err
}

// One lost acknowledgement and one definitive absence per eight leads.
// Reusing the same seed keeps the fault mix and ordering fixed across rates.
func arrivalFixture(seed, placement uint64, count int, profile latencyProfile) (map[string]*arrival, http.Handler) {
	leads := make(map[string]*arrival, count)
	rng := rand.New(rand.NewPCG(seed, 2))
	plan := profile.plan(placement, count)
	lookups, retries := 0, 0
	mux := http.NewServeMux()
	for block := 0; block < count; block += 8 {
		faults := [8]fakecrm.Fault{fakecrm.Drop, fakecrm.Absent}
		rng.Shuffle(len(faults), func(i, j int) { faults[i], faults[j] = faults[j], faults[i] })
		for i, f := range faults {
			lead := fmt.Sprintf("load_%03d", block+i)
			o := &oracle{Server: fakecrm.New(f)}
			a := &arrival{fault: f, observer: o}
			leads[lead] = a
			a.delays[0] = plan.initial[block+i]
			if f != "" {
				a.delays[1] = plan.lookup[lookups]
				lookups++
			}
			if f == fakecrm.Absent {
				a.delays[2] = plan.retry[retries]
				retries++
			}
			mux.HandleFunc("/create/"+trialTenant+"/"+lead+"/", func(w http.ResponseWriter, r *http.Request) {
				delay := a.delays[0]
				if r.Method == "GET" {
					delay = a.delays[1]
				} else if o.posts.Load() > 0 {
					delay = a.delays[2]
				}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(delay):
					o.ServeHTTP(w, r)
				}
			})
		}
	}
	return leads, mux
}

// All deadlines are relative to one start. Slow requests cannot throttle
// the offered rate. At most len(s.leads) requests exist in this trial.
func offer(ctx context.Context, server *httptest.Server, s observedStore, start time.Time, rate int) error {
	var wg sync.WaitGroup
	errs := make(chan error, len(s.leads))
	for i := range len(s.leads) {
		id := fmt.Sprintf("load_%03d", i)
		a := s.leads[id]
		a.scheduled = start.Add(time.Duration(i) * time.Second / time.Duration(rate))
		wg.Go(func() {
			body := fmt.Sprintf(`{"event_id":"evt_%03d","lead_id":%q}`, i, id)
			req, err := http.NewRequestWithContext(ctx, "POST", server.URL+"/v1/tenants/"+trialTenant+"/events", strings.NewReader(body))
			if err != nil {
				errs <- err
				return
			}
			req.Header.Set("Content-Type", "application/json")
			select {
			case <-ctx.Done():
				errs <- ctx.Err()
				return
			case <-time.After(time.Until(a.scheduled)):
			}
			a.sent = time.Now()
			res, err := server.Client().Do(req)
			if err != nil {
				errs <- err
				return
			}
			res.Body.Close()
			if res.StatusCode != http.StatusAccepted {
				errs <- fmt.Errorf("intake %s: %d", id, res.StatusCode)
			}
		})
	}
	wg.Wait()
	close(errs)
	return <-errs
}

// A coalesced wakeup covers arrivals while idle. Each idle worker
// checks the database again after the producer closes the shared channel.
func drainArrivals(ctx context.Context, s observedStore, client crm.Client, offered <-chan struct{}, completed *int) error {
	provider := &timedClient{Client: client}
	w := relay.Worker{Ledger: s, Provider: provider}
	for {
		lead, worked, err := w.Step(ctx, trialTenant)
		if err != nil {
			return err
		}
		if worked {
			a := s.leads[lead]
			end := time.Now()
			a.steps.Lock()
			a.httpTimes = append(a.httpTimes, provider.httpTime)
			a.finished = end
			if a.firstEnd.IsZero() {
				a.firstEnd = end
			}
			a.steps.Unlock()
			(*completed)++
			continue
		}
		var delay *int64
		err = s.Pool.QueryRow(ctx, `SELECT ceil(extract(epoch FROM min(available_at)-statement_timestamp())*1000000)::bigint
        FROM lead_actions WHERE tenant_id=$1 AND state IN ('ready','uncertain')`, trialTenant).Scan(&delay)
		if err != nil {
			return err
		}
		var due <-chan time.Time
		if delay != nil {
			due = time.After(time.Duration(*delay) * time.Microsecond)
		} else if offered == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-offered:
			offered = nil
		case <-s.wake:
		case <-due:
		}
	}
}

func TestControlledArrivals(t *testing.T) {
	if testing.Short() {
		t.Skip("requires real intake, lease and retry deadlines")
	}
	for _, rate := range []int{10, 20, 40} {
		t.Run(fmt.Sprintf("%d_per_second", rate), func(t *testing.T) {
			runArrivalTrial(t, arrivalCount, rate, 1, false)
		})
	}
}

func runArrivalTrial(t *testing.T, count, rate, workers int, observe bool) {
	t.Helper()
	runLatencyTrial(t, count, rate, workers, observe, fixed50, *seed)
}

func runLatencyTrial(t *testing.T, count, rate, workers int, observe bool, profile latencyProfile, placement uint64) recoverySample {
	t.Helper()
	if profile.variable && count%80 != 0 {
		t.Fatal("balanced slow calls require multiples of 80 leads")
	}
	if count <= 0 || count%8 != 0 || rate <= 0 || workers < 1 {
		t.Fatal("invalid trial configuration")
	}
	leads, handler := arrivalFixture(*seed, placement, count, profile)
	s := observedStore{testStore(t), leads, make(chan struct{}, 1)}
	provider := httptest.NewServer(handler)
	defer provider.Close()
	intake := httptest.NewServer(api.New(s))
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(count)*time.Second/time.Duration(rate)+45*time.Second)
	defer cancel()
	if observe {
		if _, err := s.Pool.Exec(ctx, observeTakeovers); err != nil {
			intake.Close()
			t.Fatal(err)
		}
	}
	offered := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers+1)
	steps := make([]int, workers)
	client := crm.New(provider.URL)
	start := time.Now()
	wg.Go(func() {
		defer close(offered)
		if err := offer(ctx, intake, s, start, rate); err != nil {
			errs <- err
			cancel()
		}
	})
	for i := range workers {
		wg.Go(func() {
			if err := drainArrivals(ctx, s, client, offered, &steps[i]); err != nil {
				errs <- err
				cancel()
			}
		})
	}
	wg.Wait()
	intake.Close() // Join receipt handlers before reading their observations.
	close(errs)
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	stats, err := s.Stats(ctx, trialTenant)
	n := int64(count)
	want := postgres.Stats{Actions: n, Events: n, Attempts: n + n/8, SecondAttempts: n / 8, Done: n, LookupDone: n / 8}
	if err != nil || stats != want {
		t.Fatal(stats, err)
	}
	total := 0
	for _, v := range steps {
		if v == 0 {
			t.Fatal("idle worker", steps)
		}
		total += v
	}
	if total != count+3*count/8 {
		t.Fatal("unexpected step counts", steps)
	}
	t.Logf("placement_seed=%d steps_per_worker=%v", placement, steps)
	reportArrivals(t, leads, start, rate, workers, profile)
	if observe {
		return reportLookups(t, ctx, s.Store, leads)
	}
	return recoverySample{}
}
