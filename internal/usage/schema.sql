CREATE TABLE IF NOT EXISTS usage_events (
                                            id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                                            created_at        TIMESTAMPTZ   NOT NULL DEFAULT now(),
    request_id        TEXT          NOT NULL,
    client            TEXT          NOT NULL,
    model             TEXT          NOT NULL,
    provider          TEXT          NOT NULL,
    prompt_tokens     INTEGER       NOT NULL,
    completion_tokens INTEGER       NOT NULL,
    cost_usd          NUMERIC(12,8) NOT NULL,
    cached            BOOLEAN       NOT NULL
    );

CREATE INDEX IF NOT EXISTS usage_events_client_created_at_idx
    ON usage_events (client, created_at);