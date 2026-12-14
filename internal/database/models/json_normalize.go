package models

import (
	"encoding/json"
	"strings"

	"gorm.io/gorm"
)

// As colunas abaixo viraram jsonb no Postgres (migration 0007): string
// vazia ou JSON inválido agora estoura 22P02 no INSERT/UPDATE. Os hooks
// normalizam antes de gravar — vazio/inválido/null vira o default da
// coluna, válido passa intocado. Defesa em profundidade: migration
// 0009 põe DEFAULT no banco para escrita que omita a coluna.

// NormalizeJSON devolve value se for JSON válido, senão o fallback.
// Exportado para Updates via map, que não disparam hooks do GORM.
func NormalizeJSON(value, fallback string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == "null" || !json.Valid([]byte(trimmed)) {
		return fallback
	}
	return value
}

func (p *ScheduledPost) BeforeSave(*gorm.DB) error {
	p.PostData = NormalizeJSON(p.PostData, "{}")
	p.ScheduleDays = NormalizeJSON(p.ScheduleDays, "[]")
	return nil
}

func (e *ChannelEvent) BeforeSave(*gorm.DB) error {
	e.Metadata = NormalizeJSON(e.Metadata, "{}")
	return nil
}

func (c *DefaultCaption) BeforeSave(*gorm.DB) error {
	c.Entities = NormalizeJSON(c.Entities, "[]")
	return nil
}

func (s *Separator) BeforeSave(*gorm.DB) error {
	s.EmojiEntitiesJSON = NormalizeJSON(s.EmojiEntitiesJSON, "[]")
	return nil
}

func (c *ServerConfig) BeforeSave(*gorm.DB) error {
	c.FixedPostBuilderPayload = NormalizeJSON(c.FixedPostBuilderPayload, "{}")
	return nil
}
