-- The config.yml settings each agent last reported.
CREATE TABLE IF NOT EXISTS host_agent_options (
    host_id TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    options JSONB NOT NULL,
    reported_at TIMESTAMP(3) NOT NULL
);
