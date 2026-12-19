// Package postgres persists event receipts and pending work in a single transaction.
package postgres

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"

	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed 001_intake.sql
var intakeSQL string

//go:embed 002_delivery.sql
var deliverySQL string

//go:embed 003_queue.sql
var queueSQL string

//go:embed 004_snapshots.sql
var snapshotsSQL string

//go:embed 005_review.sql
var reviewSQL string

type Store struct{ Pool *pgxpool.Pool }

func (s Store) Migrate(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(72705101)`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS relay_migrations (
        version int PRIMARY KEY, sha256 text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	for i, sql := range []string{intakeSQL, deliverySQL, queueSQL, snapshotsSQL, reviewSQL} {
		version := i + 1
		checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(sql)))
		var applied string
		err = tx.QueryRow(ctx, `SELECT sha256 FROM relay_migrations WHERE version=$1`, version).Scan(&applied)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if _, err = tx.Exec(ctx, sql); err != nil {
				return fmt.Errorf("apply %03d: %w", version, err)
			}
			if _, err = tx.Exec(ctx, `INSERT INTO relay_migrations(version,sha256) VALUES($1,$2)`, version, checksum); err != nil {
				return err
			}
		case err != nil:
			return err
		case applied != checksum:
			return fmt.Errorf("migration %03d checksum differs from the applied version", version)
		}
	}
	return tx.Commit(ctx)
}

func (s Store) Ready(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `SELECT a.state, e.event_id FROM lead_actions a
        JOIN source_events e USING(tenant_id,lead_id) LIMIT 0`)
	return err
}

func (s Store) Accept(ctx context.Context, e relay.Event) (relay.Receipt, error) {
	var empty relay.Receipt
	if !relay.ValidID(e.TenantID) || !relay.ValidID(e.EventID) || !relay.ValidID(e.LeadID) {
		return empty, relay.ErrInvalid
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return empty, err
	}
	defer tx.Rollback(ctx)
	action, err := tx.Exec(ctx, `INSERT INTO lead_actions(tenant_id,lead_id)
        VALUES($1,$2) ON CONFLICT (tenant_id,lead_id) DO NOTHING`, e.TenantID, e.LeadID)
	if err != nil {
		return empty, err
	}
	event, err := tx.Exec(ctx, `INSERT INTO source_events(tenant_id,event_id,lead_id)
        VALUES($1,$2,$3) ON CONFLICT (tenant_id,event_id) DO NOTHING`, e.TenantID, e.EventID, e.LeadID)
	if err != nil {
		return empty, err
	}

	// A separate statement sees a concurrent winner under READ COMMITTED.
	// On a conflicting event binding rollback also removes any speculative action.
	var a relay.Action
	err = tx.QueryRow(ctx, `SELECT a.tenant_id,a.lead_id,a.state FROM source_events e
        JOIN lead_actions a USING(tenant_id,lead_id) WHERE e.tenant_id=$1 AND e.event_id=$2`, e.TenantID, e.EventID).
		Scan(&a.TenantID, &a.LeadID, &a.State)
	if err != nil {
		return empty, err
	}
	if a.LeadID != e.LeadID {
		return empty, relay.ErrConflict
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, err
	}
	return relay.Receipt{Action: a, NewAction: action.RowsAffected() == 1, NewEvent: event.RowsAffected() == 1}, nil
}

func (s Store) Lookup(ctx context.Context, tenant, lead string) (relay.Action, error) {
	if !relay.ValidID(tenant) || !relay.ValidID(lead) {
		return relay.Action{}, relay.ErrInvalid
	}
	a := relay.Action{TenantID: tenant, LeadID: lead}
	err := s.Pool.QueryRow(ctx, `SELECT state FROM lead_actions WHERE tenant_id=$1 AND lead_id=$2`, tenant, lead).Scan(&a.State)
	if errors.Is(err, pgx.ErrNoRows) {
		return relay.Action{}, relay.ErrNotFound
	}
	return a, err
}
