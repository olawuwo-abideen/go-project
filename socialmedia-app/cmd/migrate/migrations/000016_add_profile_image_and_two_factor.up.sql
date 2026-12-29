ALTER TABLE users
  ADD COLUMN profile_image text NOT NULL DEFAULT '',
  ADD COLUMN two_factor_secret text,
  ADD COLUMN two_factor_enabled boolean NOT NULL DEFAULT FALSE,
  ADD COLUMN two_factor_last_step bigint NOT NULL DEFAULT 0,
  ADD COLUMN two_factor_failures int NOT NULL DEFAULT 0,
  ADD COLUMN two_factor_locked_until timestamp(0) with time zone;

CREATE TABLE IF NOT EXISTS account_deletion_codes (
  user_id bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  code_hash bytea NOT NULL,
  attempts int NOT NULL DEFAULT 0,
  created_at timestamp with time zone NOT NULL,
  expiry timestamp with time zone NOT NULL
);
