-- Remove comments whose post or author no longer exists. Nobody can see them,
-- and the foreign keys below can't be added while they are here.
DELETE FROM comments c
WHERE NOT EXISTS (SELECT 1 FROM posts p WHERE p.id = c.post_id)
   OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id = c.user_id);

-- parent_id is empty for a normal comment, and set for a reply.
ALTER TABLE comments
  ADD COLUMN parent_id bigint REFERENCES comments (id) ON DELETE CASCADE,
  ADD CONSTRAINT fk_comments_post FOREIGN KEY (post_id) REFERENCES posts (id) ON DELETE CASCADE,
  ADD CONSTRAINT fk_comments_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS idx_comments_parent_id ON comments (parent_id);

CREATE TABLE IF NOT EXISTS comment_likes (
  comment_id bigint NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),

  PRIMARY KEY (comment_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_comment_likes_user_id ON comment_likes (user_id);

CREATE TABLE IF NOT EXISTS comment_reports (
  id bigserial PRIMARY KEY,
  comment_id bigint NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  reason varchar(30) NOT NULL,
  details text NOT NULL DEFAULT '',
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),

  UNIQUE (comment_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_followers_follower_id ON followers (follower_id);

CREATE INDEX IF NOT EXISTS idx_posts_created_at ON posts (created_at DESC, id DESC);
