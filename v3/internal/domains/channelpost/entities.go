package channelpost

import (
	"encoding/json"
	"fmt"
	"unicode/utf16"
)

// EntityDTO é a forma serializada de Entity (mesmo formato da v2).
type EntityDTO struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"customEmojiId,omitempty"`
	UserID        int64  `json:"userId,omitempty"`
}

func toDTO(e Entity) EntityDTO {
	return EntityDTO{
		Type:          e.Type,
		Offset:        e.Offset,
		Length:        e.Length,
		URL:           e.URL,
		Language:      e.Language,
		CustomEmojiID: e.CustomEmojiID,
		UserID:        e.UserID,
	}
}

// EntitiesToJSON serializa entities para o formato usado pelo executor.
func EntitiesToJSON(entities []Entity) string {
	if len(entities) == 0 {
		return ""
	}
	dtos := make([]EntityDTO, len(entities))
	for i, e := range entities {
		dtos[i] = toDTO(e)
	}
	raw, err := json.Marshal(dtos)
	if err != nil {
		return ""
	}
	return string(raw)
}

// EntitiesFromJSON desserializa entities do formato do executor.
func EntitiesFromJSON(raw string) ([]Entity, error) {
	if raw == "" {
		return nil, nil
	}
	var dtos []EntityDTO
	if err := json.Unmarshal([]byte(raw), &dtos); err != nil {
		return nil, fmt.Errorf("entities inválidas: %w", err)
	}
	out := make([]Entity, len(dtos))
	for i, d := range dtos {
		out[i] = Entity{Type: d.Type, Offset: d.Offset, Length: d.Length, URL: d.URL, Language: d.Language, CustomEmojiID: d.CustomEmojiID, UserID: d.UserID}
	}
	return out, nil
}

// CombineEntityJSON desloca as entities da legenda configurada pelo tamanho
// do texto original (em UTF-16) e junta com as entities do post original.
func CombineEntityJSON(postEntities []Entity, captionEntitiesJSON string, shift int) string {
	caption, err := EntitiesFromJSON(captionEntitiesJSON)
	if err != nil {
		return EntitiesToJSON(postEntities)
	}

	combined := make([]EntityDTO, 0, len(postEntities)+len(caption))
	for _, e := range postEntities {
		combined = append(combined, toDTO(e))
	}
	for _, e := range caption {
		dto := toDTO(e)
		dto.Offset += shift
		combined = append(combined, dto)
	}

	raw, err := json.Marshal(combined)
	if err != nil {
		return ""
	}
	return string(raw)
}

// UTF16Len conta unidades UTF-16 (como o Telegram mede offsets).
func UTF16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}
