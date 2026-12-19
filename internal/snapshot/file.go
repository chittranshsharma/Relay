// Package snapshot reads a bounded synthetic export with a tenant and snapshot ID.
package snapshot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"

	"github.com/chittranshsharma/Relay/internal/relay"
)

type File struct {
	id   relay.Snapshot
	rows []relay.Event
}

func Read(r io.Reader) (*File, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, relay.ErrPage
	}
	f := &File{}
	f.id.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		left, right, ok := strings.Cut(scanner.Text(), ",")
		if !ok || !relay.ValidID(left) || !relay.ValidID(right) {
			return nil, relay.ErrPage
		}
		if f.id.Tenant == "" {
			f.id.Tenant, f.id.Name = left, right
			continue
		}
		f.rows = append(f.rows, relay.Event{TenantID: f.id.Tenant, EventID: left, LeadID: right})
	}
	if scanner.Err() != nil || f.id.Tenant == "" {
		return nil, relay.ErrPage
	}
	f.id.Total = len(f.rows)
	return f, nil
}

func (f *File) ID() relay.Snapshot { return f.id }

func (f *File) Page(ctx context.Context, start, end int) ([]relay.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if start < 0 || end < start || end > len(f.rows) {
		return nil, relay.ErrPage
	}
	return append([]relay.Event(nil), f.rows[start:end]...), nil
}
