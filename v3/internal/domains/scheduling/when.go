package scheduling

import (
	"fmt"
	"time"
)

// whenLayouts são os formatos aceitos para agendar um post.
var whenLayouts = []string{
	"02/01/2006 15:04",
	"02/01/2006 15:04:05",
	"02/01/06 15:04",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
}

// ParseWhen converte o texto do usuário numa data futura no fuso indicado.
func ParseWhen(raw string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	for _, layout := range whenLayouts {
		ts, err := time.ParseInLocation(layout, raw, loc)
		if err == nil {
			if !ts.After(time.Now()) {
				return time.Time{}, fmt.Errorf("a data precisa ser no futuro")
			}
			return ts, nil
		}
	}
	return time.Time{}, fmt.Errorf("formato inválido, use DD/MM/AAAA HH:MM")
}
