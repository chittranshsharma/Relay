package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLostAcknowledgementDemo(t *testing.T) {
	var out bytes.Buffer
	demo(&out)
	got := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{"write then timeout 2 done 1", "never written 1 retry 1", "lookup unavailable 2 review 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}
