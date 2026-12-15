package dto

import (
	"strings"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

func TestScheduledPostPreviewTextEWeekday(t *testing.T) {
	dto := ToScheduledPostDTO(&models.ScheduledPost{
		PostData:     `{"kind":"dashboard_post","version":1,"text":"Saiu vídeo novo no canal"}`,
		ScheduleDays: "[3]",
	})
	if dto.PreviewText != "Saiu vídeo novo no canal" {
		t.Fatalf("preview do snapshot inesperado: %q", dto.PreviewText)
	}
	if dto.Weekday == nil || *dto.Weekday != 3 {
		t.Fatalf("weekday derivado inesperado: %v", dto.Weekday)
	}

	dto = ToScheduledPostDTO(&models.ScheduledPost{
		PostData:     `{"title":"Título","body":"Corpo do post"}`,
		ScheduleDays: "[1,3]",
	})
	if dto.PreviewText != "Título\nCorpo do post" {
		t.Fatalf("preview do PostBuilder antigo inesperado: %q", dto.PreviewText)
	}
	if dto.Weekday != nil {
		t.Fatalf("vários dias não têm weekday único: %v", *dto.Weekday)
	}

	long := ToScheduledPostDTO(&models.ScheduledPost{
		PostData: `{"text":"` + strings.Repeat("a", 300) + `"}`,
	})
	if len([]rune(long.PreviewText)) != 141 {
		t.Fatalf("preview deveria truncar em 140 runes + reticências: %d", len([]rune(long.PreviewText)))
	}
}
