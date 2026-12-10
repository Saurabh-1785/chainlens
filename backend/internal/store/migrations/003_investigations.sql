CREATE TABLE ai_investigations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    wallet_id bigint NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    rule text NOT NULL,
    subject text NOT NULL,
    network text NOT NULL,
    incident jsonb NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','done','failed')),
    attempts int NOT NULL DEFAULT 0,
    next_at timestamptz NOT NULL DEFAULT now(),
    result jsonb,
    UNIQUE (wallet_id, rule, subject)
);
CREATE INDEX ai_investigations_ready ON ai_investigations(next_at,id)
    WHERE state IN ('pending','running');
