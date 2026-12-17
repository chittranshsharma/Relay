-- One destination and one operation (lead.create.v1) per tenant in this slice.
CREATE TABLE lead_actions (
  tenant_id text NOT NULL CHECK (tenant_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  lead_id text NOT NULL CHECK (lead_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  state text NOT NULL DEFAULT 'ready' CHECK (state IN ('ready','uncertain','done','review')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, lead_id)
);

CREATE TABLE source_events (
  tenant_id text NOT NULL,
  event_id text NOT NULL CHECK (event_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  lead_id text NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, event_id),
  FOREIGN KEY (tenant_id, lead_id) REFERENCES lead_actions (tenant_id, lead_id)
);
CREATE INDEX source_events_action_idx ON source_events (tenant_id, lead_id);
