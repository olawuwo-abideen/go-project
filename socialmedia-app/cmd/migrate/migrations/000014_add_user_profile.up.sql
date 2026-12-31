ALTER TABLE users
  ADD COLUMN uuid uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  ADD COLUMN first_name varchar(100) NOT NULL DEFAULT '',
  ADD COLUMN last_name varchar(100) NOT NULL DEFAULT '',
  ADD COLUMN bio text NOT NULL DEFAULT '',
  ADD COLUMN dob date,
  ADD COLUMN updated_at timestamp(0) with time zone NOT NULL DEFAULT NOW();
