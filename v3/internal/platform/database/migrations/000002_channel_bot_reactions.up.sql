ALTER TABLE channel_settings ADD COLUMN bot_reactions JSONB NOT NULL DEFAULT '[]';
ALTER TABLE channel_settings ADD COLUMN bot_reactions_position INT NOT NULL DEFAULT 0;
