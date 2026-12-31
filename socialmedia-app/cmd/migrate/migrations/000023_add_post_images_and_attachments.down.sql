UPDATE feature_flags SET description = 'Users can upload a profile image' WHERE key = 'image_uploads';

ALTER TABLE messages DROP COLUMN attachment;

DROP TABLE IF EXISTS post_images;
