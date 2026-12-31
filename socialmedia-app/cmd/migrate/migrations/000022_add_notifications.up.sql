CREATE TABLE IF NOT EXISTS notifications (
  id bigserial PRIMARY KEY,
  user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE, -- who gets it
  actor_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE, -- who did it
  type varchar(30) NOT NULL,
  post_id bigint REFERENCES posts (id) ON DELETE CASCADE,
  comment_id bigint REFERENCES comments (id) ON DELETE CASCADE,
  read_at timestamp(0) with time zone,
  deleted_at timestamp(0) with time zone,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW()
);

-- The same thing only notifies you once, so nobody can annoy you by liking and
-- unliking a post. Deleted ones stay in the table so that this still works.
CREATE UNIQUE INDEX IF NOT EXISTS idx_notifications_once
  ON notifications (user_id, actor_id, type, COALESCE(post_id, 0), COALESCE(comment_id, 0));

CREATE INDEX IF NOT EXISTS idx_notifications_user_id ON notifications (user_id, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_notifications_actor_id ON notifications (actor_id);
CREATE INDEX IF NOT EXISTS idx_notifications_post_id ON notifications (post_id);
CREATE INDEX IF NOT EXISTS idx_notifications_comment_id ON notifications (comment_id);

-- Someone with no row here has everything turned on
CREATE TABLE IF NOT EXISTS notification_preferences (
  user_id bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  likes boolean NOT NULL DEFAULT TRUE,
  comments boolean NOT NULL DEFAULT TRUE,
  follows boolean NOT NULL DEFAULT TRUE
);
