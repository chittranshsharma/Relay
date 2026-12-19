package relay

import (
	"context"
	"errors"
	"time"
)

var ErrNotReview = errors.New("action is not in review or attempt changed")

type ReviewLedger interface {
	ReviewedAttempt(context.Context, string, string) (Attempt, error)
	RecordReview(context.Context, Attempt, string, Resolution) error
}

// Recheck only obtains fresh evidence. An operator cannot assert success
// or bypass the same settlement and retry budget rules used by recovery.
func Recheck(ctx context.Context, s ReviewLedger, p LookupProvider, tenant, lead, actor string) (Decision, error) {
	if !ValidID(tenant) || !ValidID(lead) || !ValidID(actor) {
		return "", ErrInvalid
	}
	a, err := s.ReviewedAttempt(ctx, tenant, lead)
	if err != nil {
		return "", err
	}
	result := verify(ctx, p, a)
	if err = s.RecordReview(ctx, a, actor, result); err != nil {
		return "", err
	}
	return result.Decision, nil
}

type Entry struct {
	At            time.Time `json:"at"`
	Kind          string    `json:"kind"`
	Event         string    `json:"event,omitempty"`
	Attempt       int       `json:"attempt,omitempty"`
	Actor         string    `json:"actor,omitempty"`
	Outcome       string    `json:"outcome,omitempty"`
	Source        string    `json:"source,omitempty"`
	Authoritative *bool     `json:"authoritative,omitempty"`
	Settled       *bool     `json:"settled,omitempty"`
	Matches       *int      `json:"matches,omitempty"`
}
