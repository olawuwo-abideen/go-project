DROP TABLE IF EXISTS account_deletion_codes;

ALTER TABLE users
  DROP COLUMN profile_image,
  DROP COLUMN two_factor_secret,
  DROP COLUMN two_factor_enabled,
  DROP COLUMN two_factor_last_step,
  DROP COLUMN two_factor_failures,
  DROP COLUMN two_factor_locked_until;
