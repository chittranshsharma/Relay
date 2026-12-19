CREATE TABLE review_checks (
    tenant_id text NOT NULL,
    lead_id text NOT NULL,
    attempt_no integer NOT NULL,
    check_id bigint GENERATED ALWAYS AS IDENTITY,
    actor text NOT NULL CHECK (actor ~ '^[A-Za-z0-9_-]{1,64}$'),
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    outcome text NOT NULL CHECK (outcome IN ('review','done','retry')),
    evidence_source text NOT NULL CHECK (evidence_source IN ('lookup','unavailable')),
    authoritative boolean NOT NULL,
    settled boolean NOT NULL,
    matches integer,
    PRIMARY KEY (tenant_id,lead_id,check_id),
    FOREIGN KEY (tenant_id,lead_id,attempt_no)
        REFERENCES delivery_attempts (tenant_id,lead_id,attempt_no),
    CHECK (outcome='review' OR
        (evidence_source='lookup' AND authoritative AND settled AND matches IS NOT NULL
        AND ((outcome='done' AND matches=1) OR (outcome='retry' AND matches=0 AND attempt_no=1))))
);
