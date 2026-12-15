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

	// Mídia do snapshot da dashboard: nome e tipo expostos no DTO.
	withMedia := ToScheduledPostDTO(&models.ScheduledPost{
		PostData: `{"kind":"dashboard_post","version":1,"text":"Maratona","mediaFileId":"fid","mediaType":"video","mediaName":"maratona-terca.mp4"}`,
	})
	if withMedia.MediaName != "maratona-terca.mp4" || withMedia.MediaType != "video" {
		t.Fatalf("mídia do snapshot inesperada: %q/%q", withMedia.MediaName, withMedia.MediaType)
	}

	// PostBuilder antigo: só o tipo (media_type), sem nome.
	legacy := ToScheduledPostDTO(&models.ScheduledPost{
		PostData: `{"title":"T","media_type":"photo","media_file_id":"fid"}`,
	})
	if legacy.MediaName != "" || legacy.MediaType != "photo" {
		t.Fatalf("mídia legada inesperada: %q/%q", legacy.MediaName, legacy.MediaType)
	}

	// Sem mídia: campos vazios (omitempty no JSON).
	if dto.MediaName != "" || dto.MediaType != "" {
		t.Fatalf("sem mídia deveria vir vazio: %q/%q", dto.MediaName, dto.MediaType)
	}

	long := ToScheduledPostDTO(&models.ScheduledPost{
		PostData: `{"text":"` + strings.Repeat("a", 300) + `"}`,
	})
	if len([]rune(long.PreviewText)) != 141 {
		t.Fatalf("preview deveria truncar em 140 runes + reticências: %d", len([]rune(long.PreviewText)))
	}
}
