package postgres

import (
	"context"

	"github.com/chittranshsharma/Relay/internal/relay"
)

// Counts and page share a snapshot. Counts include all states matching the search.
func (s Store) Inbox(ctx context.Context, tenant, query, state string, page int) (relay.Inbox, error) {
	out := relay.Inbox{PageSize: relay.InboxPageSize}
	err := s.Pool.QueryRow(ctx, `WITH matches AS (
   SELECT lead_id,state,attempt_no AS attempts,created_at AS created
   FROM lead_actions WHERE tenant_id=$1 AND strpos(lower(lead_id),lower($2))>0
 ), page AS (
   SELECT * FROM matches WHERE $3='' OR state=$3
   ORDER BY created DESC,lead_id LIMIT $4 OFFSET $5
 )
 SELECT count(*) FILTER(WHERE state='ready'),count(*) FILTER(WHERE state='uncertain'),
        count(*) FILTER(WHERE state='review'),count(*) FILTER(WHERE state='done'),
        (SELECT coalesce(json_agg(page ORDER BY created DESC,lead_id),'[]') FROM page)
 FROM matches`, tenant, query, state, out.PageSize, (page-1)*out.PageSize).Scan(
		&out.Ready, &out.Uncertain, &out.Review, &out.Done, &out.Items)
	return out, err
}
