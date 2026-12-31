DELETE FROM feature_flags WHERE key = 'messages';

DROP TABLE IF EXISTS messages;

DROP TABLE IF EXISTS conversation_members;

DROP TABLE IF EXISTS conversations;
