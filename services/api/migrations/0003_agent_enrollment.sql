CREATE TABLE agent_registration_tokens (
    cluster_id uuid PRIMARY KEY REFERENCES clusters(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE agents (
    cluster_id uuid PRIMARY KEY REFERENCES clusters(id) ON DELETE CASCADE,
    credential_hash bytea NOT NULL UNIQUE CHECK (octet_length(credential_hash) = 32),
    registered_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz
);
