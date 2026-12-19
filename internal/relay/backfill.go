package relay

import (
	"context"
	"errors"
)

var (
	ErrSnapshotChanged = errors.New("snapshot identity or contents changed")
	ErrStaleCursor     = errors.New("cursor moved, reload snapshot progress")
	ErrPage            = errors.New("invalid snapshot page")
)

type Snapshot struct {
	Tenant, Name, Digest string
	Total                int
}

// Page returns exactly the requested half-open range of an immutable export.
type Source interface {
	ID() Snapshot
	Page(context.Context, int, int) ([]Event, error)
}

type IntakeLedger interface {
	Cursor(context.Context, Snapshot) (int, error)
	Accept(context.Context, Event) (Receipt, error)
	Advance(context.Context, Snapshot, int, int) error
}

type Progress struct {
	Position, Scanned, NewEvents, NewActions int
	Complete                                 bool
}

// Backfill reads one bounded page, overlapping the last checkpointed record.
// A crash can repeat Accept but can never checkpoint an uncommitted receipt.
func Backfill(ctx context.Context, s IntakeLedger, tenant string, source Source, size int) (Progress, error) {
	id := source.ID()
	if !ValidID(tenant) || !ValidID(id.Name) || tenant != id.Tenant || id.Total < 0 || size < 1 || size > 100 {
		return Progress{}, ErrPage
	}
	from, err := s.Cursor(ctx, id)
	if err != nil {
		return Progress{}, err
	}
	if from < 0 || from > id.Total {
		return Progress{}, ErrPage
	}
	if from == id.Total {
		return Progress{Position: from, Complete: true}, nil
	}
	start := max(0, from-1)
	end := from + min(size, id.Total-from)
	page, err := source.Page(ctx, start, end)
	if err != nil {
		return Progress{}, err
	}
	if source.ID() != id || len(page) != end-start {
		return Progress{}, ErrPage
	}
	for _, e := range page {
		if e.TenantID != tenant || !ValidID(e.EventID) || !ValidID(e.LeadID) {
			return Progress{}, ErrPage
		}
	}
	p := Progress{Position: end, Complete: end == id.Total, Scanned: len(page)}
	for _, e := range page {
		receipt, err := s.Accept(ctx, e)
		if err != nil {
			return Progress{}, err
		}
		if receipt.NewAction {
			p.NewActions++
		}
		if receipt.NewEvent {
			p.NewEvents++
		}
	}
	if err = s.Advance(ctx, id, from, end); err != nil {
		return Progress{}, err
	}
	return p, nil
}
