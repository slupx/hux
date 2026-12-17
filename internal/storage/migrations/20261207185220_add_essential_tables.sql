-- +goose Up
-- +goose StatementBegin
CREATE TABLE targets (
  id uuid PRIMARY KEY DEFAULT uuidv7(),
  name text NOT NULL,
  url text NOT NULL,
  secret text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE pipes (
  id uuid PRIMARY KEY DEFAULT uuidv7(),
  name text,
  slug text NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE connections (
  id uuid PRIMARY KEY DEFAULT uuidv7(),
  pipe_id uuid NOT NULL REFERENCES pipes ON DELETE CASCADE,
  target_id uuid NOT NULL REFERENCES targets ON DELETE CASCADE,
  UNIQUE (pipe_id, target_id)
);

CREATE INDEX idx_connections_target_id ON connections (target_id);

-- recived webhooks immutable storage
CREATE TABLE events (
  id uuid PRIMARY KEY DEFAULT uuidv7(),
  pipe_id uuid NOT NULL REFERENCES pipes ON DELETE CASCADE,
  method text NOT NULL DEFAULT 'POST',
  headers jsonb NOT NULL,
  raw_body bytea NOT NULL,
  payload jsonb,
  received_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE deliveries (
  id uuid PRIMARY KEY DEFAULT uuidv7(),
  event_id uuid NOT NULL REFERENCES events ON DELETE CASCADE,
  target_id uuid NOT NULL REFERENCES targets ON DELETE CASCADE,
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'delivered', 'dlq')),
  attempt_count int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  next_retry_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_deliveries_event_id ON deliveries (event_id);
CREATE INDEX idx_deliveries_target_id ON deliveries (target_id);
CREATE INDEX idx_deliveries_queue ON deliveries (next_retry_at)
INCLUDE (attempt_count)
WHERE status ='pending';

-- immutable storage
CREATE TABLE delivery_attempts (
  id uuid NOT NULL DEFAULT uuidv7(),
  delivery_id uuid NOT NULL REFERENCES deliveries ON DELETE CASCADE,
  status_code int,
  response_body text,
  duration_ms int NOT NULL,
  error_message text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

CREATE INDEX idx_delivery_attempts_delivery_id ON delivery_attempts (delivery_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS delivery_attempts;
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS connections;
DROP TABLE IF EXISTS pipes;
DROP TABLE IF EXISTS targets;
-- +goose StatementEnd
