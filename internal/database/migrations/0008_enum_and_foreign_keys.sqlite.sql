-- 0008 (SQLite): CHECK do enum restante via trigger (mesmo padrão da
-- 0003). FKs: a baseline do GORM já cria as declaradas nos models e o
-- SQLite de dev roda com foreign_keys ligado; FK nova aqui exigiria
-- reconstruir tabela — fica só no Postgres (produção).
CREATE TRIGGER IF NOT EXISTS trg_custom_emojis_file_type_insert
BEFORE INSERT ON custom_emojis
WHEN NEW.file_type IS NOT NULL AND NEW.file_type NOT IN ('.webp','.webm','.tgs','')
BEGIN SELECT RAISE(ABORT, 'custom_emojis.file_type inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_custom_emojis_file_type_update
BEFORE UPDATE OF file_type ON custom_emojis
WHEN NEW.file_type IS NOT NULL AND NEW.file_type NOT IN ('.webp','.webm','.tgs','')
BEGIN SELECT RAISE(ABORT, 'custom_emojis.file_type inválido'); END;
