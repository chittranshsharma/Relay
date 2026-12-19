package postgres_test

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"
	"time"
)

type latencyProfile struct {
	name     string
	mean     time.Duration
	variable bool
}

var fixed50 = latencyProfile{"fixed_50", serviceDelay, false}
var latencyProfiles = []latencyProfile{
	fixed50,
	{"mixed_50", 50 * time.Millisecond, true},
	{"fixed_90", 90 * time.Millisecond, false},
	{"mixed_90", 90 * time.Millisecond, true},
}

// Index by the position in the seeded lead list for each class of call.
// Assigning slots before dispatch keeps scheduling out of the fault model.
type latencyPlan struct{ initial, lookup, retry []time.Duration }

func (p latencyProfile) plan(seed uint64, count int) latencyPlan {
	rng := rand.New(rand.NewPCG(seed, 3))
	schedule := func(n int) []time.Duration {
		delays := make([]time.Duration, n)
		for i := range delays {
			delays[i] = p.mean
			if p.variable {
				delays[i] -= 30 * time.Millisecond
				if i < n/10 {
					delays[i] += 300 * time.Millisecond
				}
			}
		}
		rng.Shuffle(n, func(i, j int) { delays[i], delays[j] = delays[j], delays[i] })
		return delays
	}
	return latencyPlan{schedule(count), schedule(count / 4), schedule(count / 8)}
}

func TestLatencyPlan(t *testing.T) {
	for _, p := range latencyProfiles {
		t.Run(p.name, func(t *testing.T) {
			plan := p.plan(42, 400)
			if !reflect.DeepEqual(plan, p.plan(42, 400)) {
				t.Fatal("non-reproducible schedule")
			}
			if p.variable && reflect.DeepEqual(plan, p.plan(43, 400)) {
				t.Fatal("seed did not change slow calls")
			}
			for i, calls := range [][]time.Duration{plan.initial, plan.lookup, plan.retry} {
				n := []int{400, 100, 50}[i]
				var sum time.Duration
				var slow int
				if len(calls) != n {
					t.Fatal("wrong call count", i, len(calls))
				}
				for _, d := range calls {
					sum += d
					if d > p.mean {
						slow++
					}
					if d <= 0 || d >= 2*time.Second {
						t.Fatal("invalid provider delay", d)
					}
				}
				if sum != time.Duration(n)*p.mean || (p.variable && slow != n/10) || (!p.variable && slow != 0) {
					t.Fatal(i, sum, slow)
				}
			}
		})
	}
}

var placements []uint64

func init() {
	flag.Func("relay.placement", "slow-call seed for mixed latency profiles (repeatable, defaults to relay.seed)", func(value string) error {
		n, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return err
		}
		placements = append(placements, n)
		return nil
	})
}

var alternate = flag.Bool("relay.alternate", false, "run two counterbalanced rounds of mixed profiles for placements 42-46")

var placementOrder = flag.Bool("relay.placement-order", false, "alternate placements 44 and 45 with matched profile order")

type latencyTrial struct {
	round     int
	placement uint64
	profile   latencyProfile
}

func alternatingSchedule() []latencyTrial {
	var schedule []latencyTrial
	first, second := latencyProfiles[1], latencyProfiles[3]
	for round := 1; round <= 2; round++ {
		for placement := uint64(42); placement <= 46; placement++ {
			schedule = append(schedule, latencyTrial{round, placement, first}, latencyTrial{round, placement, second})
			// Five placements per round: keep alternating across the boundary
			// so every placement receives the opposite order on its repeat.
			first, second = second, first
		}
	}
	return schedule
}

// In each pair of rounds only the starting placement changes.
func placementOrderSchedule() []latencyTrial {
	var schedule []latencyTrial
	low, high := latencyProfiles[1], latencyProfiles[3]
	round := 0
	for _, profiles := range [][2]latencyProfile{{low, high}, {high, low}} {
		for _, order := range [][2]uint64{{44, 45}, {45, 44}} {
			round++
			for _, placement := range order {
				for _, profile := range profiles {
					schedule = append(schedule, latencyTrial{round, placement, profile})
				}
			}
		}
	}
	return schedule
}

func TestVariableLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("uses real provider and lease timers")
	}
	if *stability {
		if len(placements) != 0 || *alternate || *placementOrder {
			t.Fatal("relay.stability requires its own schedule")
		}
		runStability(t)
		return
	}
	if *alternate || *placementOrder {
		if len(placements) != 0 || (*alternate && *placementOrder) {
			t.Fatal("choose one schedule flag and omit relay.placement")
		}
		schedule := alternatingSchedule
		if *placementOrder {
			schedule = placementOrderSchedule
		}
		for _, trial := range schedule() {
			name := fmt.Sprintf("round_%d/placement_%d/%s", trial.round, trial.placement, trial.profile.name)
			t.Run(name, func(t *testing.T) {
				runLatencyTrial(t, 400, 20, 2, true, trial.profile, trial.placement)
			})
		}
		return
	}
	for _, p := range latencyProfiles {
		t.Run(p.name, func(t *testing.T) {
			if !p.variable || len(placements) == 0 {
				runLatencyTrial(t, 400, 20, 2, true, p, *seed)
				return
			}
			for _, placement := range placements {
				t.Run(fmt.Sprintf("placement_%d", placement), func(t *testing.T) {
					runLatencyTrial(t, 400, 20, 2, true, p, placement)
				})
			}
		})
	}
}

func TestPlacementIsolation(t *testing.T) {
	baseline, _ := arrivalFixture(42, 42, 400, latencyProfiles[1])
	for placement := uint64(42); placement <= 58; placement++ {
		low, _ := arrivalFixture(42, placement, 400, latencyProfiles[1])
		high, _ := arrivalFixture(42, placement, 400, latencyProfiles[3])
		var changed bool
		var slow [3]int
		for id, ref := range baseline {
			a, b := low[id], high[id]
			if a.fault != ref.fault || b.fault != ref.fault {
				t.Fatalf("placement %d changed fault for %s", placement, id)
			}
			changed = changed || a.delays != ref.delays
			for i, d := range a.delays {
				if d == 0 && b.delays[i] == 0 {
					continue
				}
				if (d != 20*time.Millisecond && d != 320*time.Millisecond) || b.delays[i] != d+40*time.Millisecond {
					t.Fatalf("unmatched delays %d %s %v %v", placement, id, a.delays, b.delays)
				}
				if d == 320*time.Millisecond {
					slow[i]++
				}
			}
		}
		if changed != (placement != 42) || slow != [3]int{40, 10, 5} {
			t.Fatal(placement, changed, slow)
		}
	}
}

func TestAlternatingSchedule(t *testing.T) {
	schedule := alternatingSchedule()
	if len(schedule) != 20 {
		t.Fatal(len(schedule))
	}
	for i, trial := range schedule {
		pair := i / 2
		want := "mixed_50"
		if (i+pair)%2 == 1 {
			want = "mixed_90"
		}
		if trial.round != i/10+1 || trial.placement != uint64(42+pair%5) || trial.profile.name != want || !trial.profile.variable {
			t.Fatalf("trial %d: %+v, expected %s", i, trial, want)
		}
	}
}

func TestPlacementOrderSchedule(t *testing.T) {
	schedule := placementOrderSchedule()
	if len(schedule) != 16 {
		t.Fatal(len(schedule))
	}
	for i, trial := range schedule {
		round := i/4 + 1
		wantPlacement := []uint64{44, 44, 45, 45, 45, 45, 44, 44}[i%8]
		wantProfile := "mixed_50"
		if (round <= 2 && i%2 == 1) || (round > 2 && i%2 == 0) {
			wantProfile = "mixed_90"
		}
		if trial.round != round || trial.placement != wantPlacement || trial.profile.name != wantProfile || !trial.profile.variable {
			t.Fatalf("trial %d: %+v, expected round %d placement %d %s", i, trial, round, wantPlacement, wantProfile)
		}
	}
}
