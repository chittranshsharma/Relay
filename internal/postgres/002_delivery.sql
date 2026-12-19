ALTER TABLE lead_actions ADD COLUMN attempt_no integer NOT NULL DEFAULT 0
    CHECK (attempt_no BETWEEN 0 AND 2);

CREATE TABLE delivery_attempts (
    tenant_id text NOT NULL,
    lead_id text NOT NULL,
    attempt_no integer NOT NULL CHECK (attempt_no BETWEEN 1 AND 2),
    token uuid NOT NULL DEFAULT gen_random_uuid(),
    started_at timestamptz NOT NULL DEFAULT now(),
    outcome text NOT NULL DEFAULT 'uncertain' CHECK (outcome IN ('uncertain','done','retry','review')),
    evidence_source text CHECK (evidence_source IN ('create','lookup','unavailable')),
    authoritative boolean,
    settled boolean,
    matches integer,
    resolved_at timestamptz,
    PRIMARY KEY (tenant_id,lead_id,attempt_no),
    UNIQUE (tenant_id,token),
    FOREIGN KEY (tenant_id,lead_id) REFERENCES lead_actions (tenant_id,lead_id),
    CHECK (outcome <> 'done' OR
        (authoritative IS TRUE AND settled IS TRUE AND matches IS NOT DISTINCT FROM 1
         AND evidence_source IS NOT NULL AND evidence_source <> 'unavailable'))
);
