DROP INDEX IF EXISTS idx_posts_created_at;

DROP INDEX IF EXISTS idx_followers_follower_id;

DROP TABLE IF EXISTS comment_reports;

DROP TABLE IF EXISTS comment_likes;

-- Replies would turn into normal comments, so remove them first.
DELETE FROM comments WHERE parent_id IS NOT NULL;

ALTER TABLE comments
  DROP COLUMN parent_id,
  DROP CONSTRAINT fk_comments_post,
  DROP CONSTRAINT fk_comments_user;
