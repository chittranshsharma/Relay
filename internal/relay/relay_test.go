package relay

import "testing"

func TestDecide(t *testing.T) {
	for _, tc := range []struct {
		name string
		e    Evidence
		want Decision
	}{
		{"no evidence", Evidence{}, Review},
		{"committed then reply lost", Evidence{true, true, 1}, Done},
		{"confirmed absence", Evidence{true, true, 0}, Retry},
		{"lagging negative", Evidence{false, true, 0}, Review},
		{"unsupported positive", Evidence{false, true, 1}, Review},
		{"late write possible", Evidence{true, false, 0}, Review},
		{"another write in flight", Evidence{true, false, 1}, Review},
		{"duplicate matches", Evidence{true, true, 2}, Review},
		{"invalid count", Evidence{true, true, -1}, Review},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(tc.e); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
