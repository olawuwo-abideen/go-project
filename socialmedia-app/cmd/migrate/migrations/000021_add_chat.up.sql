CREATE TABLE IF NOT EXISTS conversations (
  id bigserial PRIMARY KEY,
  -- "1:2" for a private chat between users 1 and 2, lowest ID first.
  -- UNIQUE means two people can never end up with two chats.
  direct_key varchar(50) UNIQUE,
  created_by bigint REFERENCES users(id) ON DELETE SET NULL,
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS conversation_members (
  conversation_id bigint NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  last_read_message_id bigint NOT NULL DEFAULT 0,
  joined_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),
  PRIMARY KEY (conversation_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_conversation_members_user_id ON conversation_members (user_id);

CREATE TABLE IF NOT EXISTS messages (
  id bigserial PRIMARY KEY,
  conversation_id bigint NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  sender_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  content text NOT NULL,
  -- Made by the app that sends the message, so sending it again doesn't save it twice
  client_id varchar(64),
  created_at timestamp(0) with time zone NOT NULL DEFAULT NOW(),
  UNIQUE (conversation_id, sender_id, client_id)
);

CREATE INDEX IF NOT EXISTS idx_messages_conversation_id ON messages (conversation_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_sender_id ON messages (sender_id);

INSERT INTO feature_flags (key, description) VALUES
  ('messages', 'Users can send private messages')
ON CONFLICT (key) DO NOTHING;
