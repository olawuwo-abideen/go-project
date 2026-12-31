-- Only the name of the file in S3 is saved. The link is made when someone looks at it.
CREATE TABLE IF NOT EXISTS post_images (
  id bigserial PRIMARY KEY,
  post_id bigint NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
  image_key text NOT NULL,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_post_images_post_id ON post_images (post_id);

-- {"key", "name", "type", "size"}, or empty for a normal message
ALTER TABLE messages ADD COLUMN attachment jsonb;

UPDATE feature_flags SET description = 'Users can upload images and files' WHERE key = 'image_uploads';
