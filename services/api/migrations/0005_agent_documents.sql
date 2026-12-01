CREATE TABLE agent_cluster_documents (
    cluster_id uuid NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('topology', 'security')),
    payload jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (cluster_id, kind)
);
