CREATE TABLE chain_observations (
    chain_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('balance', 'block', 'transaction')),
    identifier text NOT NULL,
    payload jsonb NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, kind, identifier)
);
