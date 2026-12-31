CREATE OR REPLACE FUNCTION can_see_posts(viewer bigint, author bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT viewer = author OR (
    NOT is_blocked(viewer, author)
    AND (
      EXISTS (SELECT 1 FROM users WHERE id = author AND NOT is_private)
      OR EXISTS (SELECT 1 FROM followers WHERE user_id = viewer AND follower_id = author)
    )
  )
$$;

DROP TABLE IF EXISTS feature_flags;

DROP TABLE IF EXISTS admin_audit_logs;

DROP TABLE IF EXISTS admin_sessions;

ALTER TABLE comment_reports DROP COLUMN status, DROP COLUMN admin_note;

ALTER TABLE user_reports DROP COLUMN admin_note;

ALTER TABLE comments DROP COLUMN removed_at, DROP COLUMN removed_reason;

ALTER TABLE posts DROP COLUMN removed_at, DROP COLUMN removed_reason;

ALTER TABLE users DROP COLUMN suspended_until, DROP COLUMN banned_at, DROP COLUMN moderation_reason;
