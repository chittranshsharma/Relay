package postgres

import (
	"context"
	"errors"

	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5"
)

func (s Store) ReviewedAttempt(ctx context.Context, tenant, lead string) (relay.Attempt, error) {
	a := relay.Attempt{Tenant: tenant, Lead: lead}
	err := s.Pool.QueryRow(ctx, `SELECT attempt_no,token::text FROM lead_actions
        JOIN delivery_attempts USING(tenant_id,lead_id,attempt_no)
        WHERE tenant_id=$1 AND lead_id=$2 AND state='review' AND outcome='review'`, tenant, lead).Scan(&a.Number, &a.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		err = relay.ErrNotReview
	}
	return a, err
}

// Keep the original attempt decision intact. Only the winner for this
// reviewed attempt can publish the new state and its supporting audit row.
func (s Store) RecordReview(ctx context.Context, a relay.Attempt, actor string, r relay.Resolution) error {
	e := r.Evidence
	result, err := s.Pool.Exec(ctx, `WITH checked AS (
        UPDATE lead_actions l SET state=CASE WHEN $6='retry' THEN 'ready' ELSE $6 END,
            available_at=clock_timestamp()+interval '1 second'
        FROM delivery_attempts d
        WHERE l.tenant_id=$1 AND l.lead_id=$2 AND l.attempt_no=$3 AND l.state='review'
          AND (d.tenant_id,d.lead_id,d.attempt_no)=(l.tenant_id,l.lead_id,l.attempt_no)
          AND d.token=$4 AND d.outcome='review'
        RETURNING l.tenant_id,l.lead_id,l.attempt_no)
        INSERT INTO review_checks(tenant_id,lead_id,attempt_no,actor,outcome,evidence_source,authoritative,settled,matches)
        SELECT tenant_id,lead_id,attempt_no,$5,$6,$7,$8,$9,
            CASE WHEN $7='unavailable' THEN NULL ELSE $10::integer END FROM checked`,
		a.Tenant, a.Lead, a.Number, a.Token, actor, r.Decision, r.Source, e.Authoritative, e.Settled, e.Matches)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return relay.ErrNotReview
	}
	return nil
}

func (s Store) Timeline(ctx context.Context, tenant, lead string) ([]relay.Entry, error) {
	rows, err := s.Pool.Query(ctx, `WITH attempts AS (
        SELECT * FROM delivery_attempts WHERE tenant_id=$1 AND lead_id=$2
    ), history AS (
        SELECT received_at AS at,'event' AS kind,event_id,0 AS num,'' AS actor,'' AS outcome,
               '' AS source,NULL::boolean AS authoritative,NULL::boolean AS settled,NULL::int AS matches,0 AS seq
        FROM source_events WHERE tenant_id=$1 AND lead_id=$2
        UNION ALL
        SELECT started_at,'attempt','',attempt_no,'','','',NULL,NULL,NULL,0 FROM attempts
        UNION ALL
        SELECT resolved_at,'decision','',attempt_no,'',outcome,evidence_source,
               authoritative,settled,matches,0 FROM attempts WHERE resolved_at IS NOT NULL
        UNION ALL
        SELECT checked_at,'recheck','',attempt_no,actor,outcome,evidence_source,
               authoritative,settled,matches,check_id FROM review_checks WHERE tenant_id=$1 AND lead_id=$2
    ) SELECT at,kind,event_id,num,actor,outcome,source,authoritative,settled,matches
      FROM history ORDER BY at,num,seq,kind,event_id`, tenant, lead)
	if err != nil {
		return nil, err
	}
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[relay.Entry])
	if err == nil && len(entries) == 0 {
		return nil, relay.ErrNotFound
	}
	return entries, err
}
