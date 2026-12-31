-- Moderation
ALTER TABLE users
  ADD COLUMN suspended_until timestamp(0) with time zone,
  ADD COLUMN banned_at timestamp(0) with time zone,
  ADD COLUMN moderation_reason text NOT NULL DEFAULT '';

-- Removed posts and comments are hidden, not deleted, so there is still a record.
ALTER TABLE posts
  ADD COLUMN removed_at timestamp(0) with time zone,
  ADD COLUMN removed_reason text NOT NULL DEFAULT '';

ALTER TABLE comments
  ADD COLUMN removed_at timestamp(0) with time zone,
  ADD COLUMN removed_reason text NOT NULL DEFAULT '';

ALTER TABLE user_reports ADD COLUMN admin_note text NOT NULL DEFAULT '';

ALTER TABLE comment_reports
  ADD COLUMN status varchar(20) NOT NULL DEFAULT 'pending',
  ADD COLUMN admin_note text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS admin_sessions (
  id uuid PRIMARY KEY,
  email varchar(255) NOT NULL,
  expiry timestamp(0) with time zone NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_audit_logs (
  id bigserial PRIMARY KEY,
  admin_email varchar(255) NOT NULL,
  action varchar(50) NOT NULL,
  target_type varchar(30) NOT NULL DEFAULT '',
  target_id varchar(50) NOT NULL DEFAULT '',
  details jsonb NOT NULL DEFAULT '{}',
  ip varchar(64) NOT NULL DEFAULT '',
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS feature_flags (
  id serial PRIMARY KEY,
  key varchar(50) NOT NULL UNIQUE,
  description text NOT NULL,
  enabled boolean NOT NULL DEFAULT TRUE,
  updated_at timestamp(0) with time zone NOT NULL DEFAULT NOW()
);

INSERT INTO feature_flags (key, description) VALUES
  ('signups', 'New people can create an account'),
  ('posts', 'Users can create posts'),
  ('comments', 'Users can write comments and replies'),
  ('image_uploads', 'Users can upload a profile image')
ON CONFLICT (key) DO NOTHING;

-- Same rule as before, but nobody else can see a banned user's posts.
CREATE OR REPLACE FUNCTION can_see_posts(viewer bigint, author bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT viewer = author OR (
    NOT is_blocked(viewer, author)
    AND EXISTS (
      SELECT 1 FROM users
      WHERE id = author AND banned_at IS NULL AND (
        NOT is_private
        OR EXISTS (SELECT 1 FROM followers WHERE user_id = viewer AND follower_id = author)
      )
    )
  )
$$;
