package relay

import (
	"context"
	"errors"
	"testing"
)

type badPage struct {
	id   Snapshot
	mode string
}

func (p *badPage) ID() Snapshot { return p.id }
func (p *badPage) Page(ctx context.Context, start, end int) ([]Event, error) {
	page := []Event{{TenantID: "a", EventID: "one", LeadID: "lead1"}, {TenantID: "a", EventID: "two", LeadID: "lead2"}}
	switch p.mode {
	case "read":
		return nil, context.DeadlineExceeded
	case "short":
		return page[:1], nil
	case "changed":
		p.id.Name = "new"
	case "tenant":
		page[1].TenantID = "b"
	case "invalid":
		page[1].LeadID = ""
	}
	return page, nil
}

type untouched struct{ t *testing.T }

func (untouched) Cursor(context.Context, Snapshot) (int, error) { return 0, nil }
func (u untouched) Accept(context.Context, Event) (Receipt, error) {
	u.t.Fatal("accepted part of an invalid page")
	return Receipt{}, nil
}
func (u untouched) Advance(context.Context, Snapshot, int, int) error {
	u.t.Fatal("advanced invalid page")
	return nil
}

func TestRejectInvalidPageBeforeIntake(t *testing.T) {
	for _, mode := range []string{"read", "short", "changed", "tenant", "invalid"} {
		p := &badPage{Snapshot{Tenant: "a", Name: "s", Total: 2}, mode}
		_, err := Backfill(t.Context(), untouched{t}, "a", p, 2)
		want := ErrPage
		if mode == "read" {
			want = context.DeadlineExceeded
		}
		if !errors.Is(err, want) {
			t.Fatal(mode, err)
		}
	}
}
