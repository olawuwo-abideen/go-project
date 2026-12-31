DROP FUNCTION IF EXISTS can_see_posts(bigint, bigint);

DROP FUNCTION IF EXISTS is_blocked(bigint, bigint);

DROP TABLE IF EXISTS user_reports;

DROP TABLE IF EXISTS follow_requests;

DROP TABLE IF EXISTS user_blocks;

ALTER TABLE users DROP COLUMN is_private;
