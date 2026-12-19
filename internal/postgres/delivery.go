package postgres

import (
	"context"
	"errors"

	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5"
)

func (s Store) Claim(ctx context.Context, tenant, lead string) (relay.Attempt, bool, error) {
	return claim(ctx, s.Pool, tenant, lead)
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func claim(ctx context.Context, q querier, tenant, lead string) (relay.Attempt, bool, error) {
	a := relay.Attempt{Tenant: tenant, Lead: lead}
	// Publish the attempt and action together, including for manual sends.
	err := q.QueryRow(ctx, `WITH claimed AS (
        UPDATE lead_actions SET state='uncertain',attempt_no=attempt_no+1,
            available_at=clock_timestamp()+interval '5 seconds'
        WHERE tenant_id=$1 AND lead_id=$2 AND state='ready' AND attempt_no<2 AND available_at<=clock_timestamp()
        RETURNING tenant_id,lead_id,attempt_no)
        INSERT INTO delivery_attempts(tenant_id,lead_id,attempt_no)
        SELECT * FROM claimed RETURNING token::text,attempt_no`, tenant, lead).Scan(&a.Token, &a.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

func (s Store) Pending(ctx context.Context, tenant, lead string) (relay.Attempt, bool, error) {
	a := relay.Attempt{Tenant: tenant, Lead: lead}
	err := s.Pool.QueryRow(ctx, `SELECT token::text,attempt_no FROM delivery_attempts
        JOIN lead_actions USING(tenant_id,lead_id,attempt_no)
        WHERE tenant_id=$1 AND lead_id=$2 AND state='uncertain' AND outcome='uncertain' AND lease_id IS NULL`, tenant, lead).Scan(&a.Token, &a.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

func (s Store) Resolve(ctx context.Context, a relay.Attempt, r relay.Resolution) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	state := string(r.Decision)
	if r.Decision == relay.Retry {
		state = "ready"
	}
	// Lock the action first, as in Take. An expired holder cannot finish even
	// before another worker has installed a replacement lease.
	// Evaluate the deadline after any wait for the row lock.
	if _, err = tx.Exec(ctx, `SELECT 1 FROM lead_actions
        WHERE tenant_id=$1 AND lead_id=$2 FOR UPDATE`, a.Tenant, a.Lead); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `UPDATE lead_actions SET state=$4,lease_id=NULL,
        available_at=clock_timestamp()+CASE WHEN $4='ready' AND lease_id IS NOT NULL
            THEN interval '1 second' ELSE interval '0 seconds' END
        WHERE tenant_id=$1 AND lead_id=$2 AND attempt_no=$3 AND state='uncertain'
          AND coalesce(lease_id::text,'')=$5
          AND (lease_id IS NULL OR available_at>clock_timestamp())`, a.Tenant, a.Lead, a.Number, state, a.Lease)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("action changed or lease expired")
	}
	e := r.Evidence
	result, err = tx.Exec(ctx, `UPDATE delivery_attempts
        SET outcome=$5,evidence_source=$6,authoritative=$7,settled=$8,
        matches=CASE WHEN $6='unavailable' THEN NULL ELSE $9::integer END,resolved_at=now()
        WHERE tenant_id=$1 AND lead_id=$2 AND attempt_no=$3 AND token=$4 AND outcome='uncertain'`,
		a.Tenant, a.Lead, a.Number, a.Token, r.Decision, r.Source, e.Authoritative, e.Settled, e.Matches)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("attempt no longer pending")
	}
	return tx.Commit(ctx)
}
