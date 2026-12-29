-- One row per login. Deleting the row logs that device out.
CREATE TABLE IF NOT EXISTS sessions (
  id uuid PRIMARY KEY,
  user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  expiry timestamp(0) with time zone NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions (user_id);

CREATE TABLE IF NOT EXISTS password_resets (
  token bytea PRIMARY KEY,
  user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  expiry timestamp(0) with time zone NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_password_resets_user_id ON password_resets (user_id);
