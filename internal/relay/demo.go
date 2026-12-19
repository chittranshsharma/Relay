package relay

type Scenario struct {
	Name     string
	Blind    int
	Decision Decision
	Rows     int
}

// Scenarios models a duplicate-permitting CRM with a lost acknowledgement.
// Only the simulator knows how many writes actually landed.
func Scenarios() []Scenario {
	var result []Scenario
	for _, c := range []struct {
		name     string
		rows     int
		verified bool
	}{
		{"write then timeout", 1, true}, {"never written", 0, true}, {"lookup unavailable", 1, false},
	} {
		e := Evidence{}
		if c.verified {
			e = Evidence{Authoritative: true, Settled: true, Matches: c.rows}
		}
		d := Decide(e)
		after := c.rows
		if d == Retry {
			after++
		}
		result = append(result, Scenario{c.name, c.rows + 1, d, after})
	}
	return result
}
