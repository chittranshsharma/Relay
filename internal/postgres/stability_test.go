package postgres_test

import (
	"cmp"
	"flag"
	"fmt"
	"testing"
	"time"
)

func TestStabilityAccounting(t *testing.T) {
	// Unchanged, reversed and tied comparisons must stay separate.
	var got rankChanges
	for _, signs := range [][2]int{{-1, -1}, {1, 1}, {1, -1}, {-1, 1}, {0, 1}, {-1, 0}, {0, 0}} {
		got.add(signs[0], signs[1])
	}
	if got != (rankChanges{Stable: 2, Reversed: 2, Tied: 3}) {
		t.Fatal(got)
	}
	for i, want := range [4][2]uint64{{47, 48}, {48, 47}, {48, 47}, {47, 48}} {
		if order := stabilityOrder(47, i); order != want {
			t.Fatal(i, order)
		}
	}
}

var stability = flag.Bool("relay.stability", false, "compare fresh placement pairs at 90 ms")

type recoverySample struct {
	n, late int
	p95     time.Duration
}

type rankChanges struct{ Stable, Reversed, Tied int }

func (c *rankChanges) add(x, y int) {
	switch {
	case x == 0 || y == 0:
		c.Tied++
	case x == y:
		c.Stable++
	default:
		c.Reversed++
	}
}

func stabilityOrder(a uint64, round int) [2]uint64 {
	if round == 1 || round == 2 {
		return [2]uint64{a + 1, a}
	}
	return [2]uint64{a, a + 1}
}

func runStability(t *testing.T) {
	var swappedLate, swappedLag, sameLate, sameLag, agreement rankChanges
	complete := true
pairs:
	for a := uint64(47); a <= 57; a += 2 {
		var late, lag [4]int
		for round := range late {
			var result [2]recoverySample
			for _, placement := range stabilityOrder(a, round) {
				name := fmt.Sprintf("pair_%d_%d/round_%d/placement_%d", a, a+1, round+1, placement)
				if !t.Run(name, func(t *testing.T) {
					result[placement-a] = runLatencyTrial(t, 400, 20, 2, true, latencyProfiles[3], placement)
				}) {
					return
				}
			}
			// A filtered or skipped trial cannot supply a zero-valued observation.
			if result[0].n == 0 || result[1].n == 0 {
				complete = false
				continue pairs
			}
			x, y := result[0], result[1]
			late[round] = cmp.Compare(x.late, y.late)
			lag[round] = cmp.Compare(x.p95, y.p95)
			agreement.add(late[round], lag[round])
			t.Logf("pair=%d/%d round=%d late=%d/%d lag=%v/%v", a, a+1, round+1, x.late, y.late, x.p95, y.p95)
		}
		for _, i := range []int{0, 2} {
			swappedLate.add(late[i], late[i+1])
			swappedLag.add(lag[i], lag[i+1])
		}
		for _, i := range []int{0, 1} {
			sameLate.add(late[i], late[3-i])
			sameLag.add(lag[i], lag[3-i])
		}
	}
	if !complete {
		t.Skip("incomplete schedule, no stability summary")
	}
	t.Logf("swapped late=%+v lag=%+v", swappedLate, swappedLag)
	t.Logf("same late=%+v lag=%+v", sameLate, sameLag)
	t.Logf("metrics agree=%d disagree=%d tied=%d", agreement.Stable, agreement.Reversed, agreement.Tied)
}
