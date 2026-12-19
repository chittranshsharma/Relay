package postgres

import (
	"context"

	"github.com/chittranshsharma/Relay/internal/relay"
)

// Pin the export before intake. A competing import cannot replace the digest.
func (s Store) Cursor(ctx context.Context, id relay.Snapshot) (int, error) {
	_, err := s.Pool.Exec(ctx, `INSERT INTO snapshot_cursors(tenant_id,snapshot_id,digest,total)
        VALUES($1,$2,$3,$4) ON CONFLICT (tenant_id,snapshot_id) DO NOTHING`, id.Tenant, id.Name, id.Digest, id.Total)
	if err != nil {
		return 0, err
	}
	var digest string
	var total, pos int
	err = s.Pool.QueryRow(ctx, `SELECT digest,total,position FROM snapshot_cursors
        WHERE tenant_id=$1 AND snapshot_id=$2`, id.Tenant, id.Name).Scan(&digest, &total, &pos)
	if err != nil {
		return 0, err
	}
	if digest != id.Digest || total != id.Total {
		return 0, relay.ErrSnapshotChanged
	}
	return pos, nil
}

func (s Store) Advance(ctx context.Context, id relay.Snapshot, from, to int) error {
	result, err := s.Pool.Exec(ctx, `UPDATE snapshot_cursors SET position=$6,updated_at=clock_timestamp()
        WHERE tenant_id=$1 AND snapshot_id=$2 AND digest=$3 AND total=$4
          AND position=$5 AND position<$6 AND total>=$6`, id.Tenant, id.Name, id.Digest, id.Total, from, to)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return relay.ErrStaleCursor
	}
	return nil
}
