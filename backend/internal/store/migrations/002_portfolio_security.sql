CREATE TABLE wallets (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    network text NOT NULL,
    chain_id text NOT NULL,
    address text NOT NULL,
    label text NOT NULL,
    low_balance text NOT NULL DEFAULT '',
    large_transfer text NOT NULL DEFAULT '',
    revision bigint NOT NULL DEFAULT 1,
    UNIQUE (network, chain_id, address)
);

CREATE TABLE wallet_states (
    wallet_id bigint PRIMARY KEY REFERENCES wallets(id) ON DELETE CASCADE,
    payload jsonb NOT NULL
);

CREATE TABLE wallet_transactions (
    wallet_id bigint NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    hash text NOT NULL,
    occurred_at timestamptz NOT NULL,
    payload jsonb NOT NULL,
    PRIMARY KEY (wallet_id, hash)
);
CREATE INDEX wallet_transactions_time ON wallet_transactions (wallet_id, occurred_at DESC);

CREATE TABLE portfolio_version (
    singleton boolean PRIMARY KEY CHECK (singleton),
    version bigint NOT NULL
);
INSERT INTO portfolio_version VALUES (true, 0);

CREATE TABLE portfolio_snapshots (
    bucket timestamptz PRIMARY KEY,
    total_usd text NOT NULL
);

CREATE TABLE security_outbox (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    wallet_id bigint NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    revision bigint NOT NULL,
    payload jsonb NOT NULL
);

CREATE TABLE incidents (
    wallet_id bigint NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    rule text NOT NULL,
    subject text NOT NULL,
    severity text NOT NULL CHECK (severity IN ('low', 'medium', 'high')),
    detail text NOT NULL,
    first_seen timestamptz NOT NULL,
    last_seen timestamptz NOT NULL,
    PRIMARY KEY (wallet_id, rule, subject)
);
