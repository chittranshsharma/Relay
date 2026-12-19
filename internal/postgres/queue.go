package postgres

import (
	"context"
	"errors"

	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5"
)

// Take locks a single due row only until the intent and lease commit.
// An expired lease transfers ownership of lookup, never permission to resend.
func (s Store) Take(ctx context.Context, tenant string) (relay.Attempt, bool, error) {
	var a relay.Attempt
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return a, false, err
	}
	defer tx.Rollback(ctx)
	a.Tenant = tenant
	err = tx.QueryRow(ctx, `SELECT lead_id,attempt_no,state='uncertain' FROM lead_actions
        WHERE tenant_id=$1 AND state IN ('ready','uncertain') AND available_at<=statement_timestamp()
        ORDER BY available_at,created_at,lead_id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant).Scan(&a.Lead, &a.Number, &a.Recover)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if a.Recover {
		err = tx.QueryRow(ctx, `SELECT token::text FROM delivery_attempts
        WHERE tenant_id=$1 AND lead_id=$2 AND attempt_no=$3 AND outcome='uncertain'`, tenant, a.Lead, a.Number).Scan(&a.Token)
	} else {
		var claimed bool
		a, claimed, err = claim(ctx, tx, tenant, a.Lead)
		if err == nil && !claimed {
			return a, false, errors.New("ready action could not be claimed")
		}
	}
	if err != nil {
		return a, false, err
	}
	err = tx.QueryRow(ctx, `UPDATE lead_actions SET lease_id=gen_random_uuid(),
        available_at=clock_timestamp()+interval '5 seconds'
        WHERE tenant_id=$1 AND lead_id=$2 AND attempt_no=$3 AND state='uncertain'
        RETURNING lease_id::text`, tenant, a.Lead, a.Number).Scan(&a.Lease)
	if err != nil {
		return a, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return a, false, err
	}
	return a, true, nil
}
