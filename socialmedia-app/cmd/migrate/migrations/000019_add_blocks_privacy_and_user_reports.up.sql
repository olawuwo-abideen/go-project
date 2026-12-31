ALTER TABLE users ADD COLUMN is_private boolean NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS user_blocks (
  blocker_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  blocked_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),

  PRIMARY KEY (blocker_id, blocked_id),
  CHECK (blocker_id <> blocked_id)
);

CREATE INDEX IF NOT EXISTS idx_user_blocks_blocked_id ON user_blocks (blocked_id);

-- A request waits here until the owner of a private account accepts it.
CREATE TABLE IF NOT EXISTS follow_requests (
  requester_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  target_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),

  PRIMARY KEY (requester_id, target_id)
);

CREATE INDEX IF NOT EXISTS idx_follow_requests_target_id ON follow_requests (target_id);

CREATE TABLE IF NOT EXISTS user_reports (
  id bigserial PRIMARY KEY,
  reporter_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  reported_user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  reason varchar(30) NOT NULL,
  details text NOT NULL DEFAULT '',
  status varchar(20) NOT NULL DEFAULT 'pending',
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),

  UNIQUE (reporter_id, reported_user_id)
);

-- True if either person has blocked the other.
CREATE FUNCTION is_blocked(a bigint, b bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT EXISTS (
    SELECT 1 FROM user_blocks
    WHERE (blocker_id = a AND blocked_id = b) OR (blocker_id = b AND blocked_id = a)
  )
$$;

-- The one rule for who can see an account's posts. Every query uses it:
-- your own, or not blocked and either public or someone you follow.
CREATE FUNCTION can_see_posts(viewer bigint, author bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT viewer = author OR (
    NOT is_blocked(viewer, author)
    AND (
      EXISTS (SELECT 1 FROM users WHERE id = author AND NOT is_private)
      OR EXISTS (SELECT 1 FROM followers WHERE user_id = viewer AND follower_id = author)
    )
  )
$$;
