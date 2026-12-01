CREATE TABLE agent_cluster_summaries (
    cluster_id uuid PRIMARY KEY REFERENCES clusters(id) ON DELETE CASCADE,
    namespaces integer NOT NULL CHECK (namespaces BETWEEN 0 AND 10000000),
    pods integer NOT NULL CHECK (pods BETWEEN 0 AND 10000000),
    services integer NOT NULL CHECK (services BETWEEN 0 AND 10000000),
    observed_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
