// Package relay defines the local lead-create contract and recovery policy.
package relay

import (
	"errors"
	"regexp"
)

var (
	ErrConflict = errors.New("event ID already belongs to another lead")
	ErrNotFound = errors.New("lead action not found")
	ErrInvalid  = errors.New("invalid identifier")
	id          = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func ValidID(s string) bool { return id.MatchString(s) }

type Event struct {
	TenantID string
	EventID  string
	LeadID   string
}

// The only operation in v1 is creating a single lead in a single destination.
type Action struct {
	TenantID string `json:"tenant_id"`
	LeadID   string `json:"lead_id"`
	State    string `json:"state"`
}

type Receipt struct {
	Action
	NewAction bool `json:"new_action"`
	NewEvent  bool `json:"new_event"`
}

// Evidence describes what is known after an ambiguous remote write.
type Evidence struct {
	Authoritative bool // Read identifies effects of this exact action.
	Settled       bool // No earlier attempt can still commit.
	Matches       int
}

type Decision string

const (
	Done   Decision = "done"
	Retry  Decision = "retry"
	Review Decision = "review"
)

// Decide evaluates provider evidence for both the simulation and worker.
// A missing row from an eventually consistent read cannot justify a retry.
func Decide(e Evidence) Decision {
	if !e.Authoritative || !e.Settled {
		return Review
	}
	switch e.Matches {
	case 0:
		return Retry
	case 1:
		return Done
	default:
		return Review
	}
}
