-- For ready work this is the earliest send time. For uncertain work it
-- is the earliest time a queue worker may take over for lookup only.
ALTER TABLE lead_actions
    ADD COLUMN available_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN lease_id uuid,
    ADD CONSTRAINT lease_only_while_uncertain CHECK (lease_id IS NULL OR state='uncertain');

CREATE INDEX lead_actions_due ON lead_actions (tenant_id, available_at, created_at, lead_id)
    WHERE state IN ('ready','uncertain');
