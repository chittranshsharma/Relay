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

func TestCommandArguments(t *testing.T) {
	for _, args := range [][]string{
		nil, {"stats"}, {"stats", "bad id"}, {"stats", "a", "extra"},
		{"backfill", "a"}, {"backfill", "bad id", "file"}, {"timeline", "a"},
		{"recheck", "a", "l"}, {"recheck", "a", "l", "bad id"}, {"work", "a", "extra"},
	} {
		if validateArgs(args) == nil {
			t.Fatal(args)
		}
	}
	for _, args := range [][]string{{"stats", "a"}, {"backfill", "a", "examples/snapshot.csv"}, {"timeline", "a", "l"}, {"recheck", "a", "l", "op"}} {
		if err := validateArgs(args); err != nil {
			t.Fatal(args, err)
		}
	}
}

func TestTenantConfiguration(t *testing.T) {
	for _, tc := range []struct {
		tenant, token string
		valid         bool
	}{
		{"", "", false}, {"a", "", false}, {"", strings.Repeat("a", 32), false}, {"a", "short", false}, {"a", strings.Repeat("a", 32), true},
	} {
		t.Setenv("RELAY_HTTP_TENANT", tc.tenant)
		t.Setenv("RELAY_HTTP_TOKEN", tc.token)
		if _, err := intakeHandler(nil); (err == nil) != tc.valid {
			t.Fatal("unexpected configuration result", err)
		}
	}
}
