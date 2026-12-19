package postgres

import (
	"context"

	"github.com/chittranshsharma/Relay/internal/relay"
)

// Stats describes ledger facts only. Intent counts cannot tell us how many
// requests reached the provider, or how many rows exist there.
type Stats struct {
	Events         int64 `json:"events"`
	Actions        int64 `json:"actions"`
	Ready          int64 `json:"ready"`
	Uncertain      int64 `json:"uncertain"`
	Done           int64 `json:"done"`
	Review         int64 `json:"review"`
	DueSend        int64 `json:"due_send"`
	DueLookup      int64 `json:"due_lookup"`
	Attempts       int64 `json:"attempts"`
	SecondAttempts int64 `json:"second_attempts"`
	LookupDone     int64 `json:"lookup_done"`
	Unavailable    int64 `json:"unavailable_decisions"`
	Rechecks       int64 `json:"rechecks"`
	OpenSnapshots  int64 `json:"open_snapshots"`
	Remaining      int64 `json:"remaining_snapshot_rows"`
}

// Use one statement snapshot. Aggregate each relation independently to avoid
// multiplying counts for leads with several events, attempts or rechecks.
func (s Store) Stats(ctx context.Context, tenant string) (Stats, error) {
	var m Stats

	if !relay.ValidID(tenant) {
		return m, relay.ErrInvalid
	}
	err := s.Pool.QueryRow(ctx, `WITH actions AS (
    SELECT count(*),
        count(*) FILTER (WHERE state='ready'),
        count(*) FILTER (WHERE state='uncertain'),
        count(*) FILTER (WHERE state='done'),
        count(*) FILTER (WHERE state='review'),
        count(*) FILTER (WHERE state='ready' AND available_at<=statement_timestamp()),
        count(*) FILTER (WHERE state='uncertain' AND available_at<=statement_timestamp())
    FROM lead_actions WHERE tenant_id=$1
 ), attempts AS (
    SELECT count(*) AS intents,count(*) FILTER (WHERE attempt_no=2) AS retries,
        count(*) FILTER (WHERE outcome='done' AND evidence_source='lookup') AS verified,
        count(*) FILTER (WHERE evidence_source='unavailable') AS unavailable
    FROM delivery_attempts WHERE tenant_id=$1
 ), checks AS (
    SELECT count(*) AS rechecks,count(*) FILTER (WHERE outcome='done') AS verified,
        count(*) FILTER (WHERE evidence_source='unavailable') AS unavailable
    FROM review_checks WHERE tenant_id=$1
 ), snapshots AS (
    SELECT count(*),coalesce(sum(total-position),0)
    FROM snapshot_cursors WHERE tenant_id=$1 AND position<total
 )
 SELECT (SELECT count(*) FROM source_events WHERE tenant_id=$1),actions.*,
        attempts.intents,attempts.retries,attempts.verified+checks.verified,
        attempts.unavailable+checks.unavailable,checks.rechecks,snapshots.*
 FROM actions,attempts,checks,snapshots`, tenant).Scan(
		&m.Events, &m.Actions, &m.Ready, &m.Uncertain, &m.Done, &m.Review, &m.DueSend, &m.DueLookup,
		&m.Attempts, &m.SecondAttempts, &m.LookupDone, &m.Unavailable, &m.Rechecks,
		&m.OpenSnapshots, &m.Remaining)

	return m, err
}
