package services

import (
	"strings"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/utils"
)

func TestValidateButtonFields(t *testing.T) {
	if err := validateButtonFields("Site", "https://example.com", ""); err != nil {
		t.Fatalf("botão válido recusado: %v", err)
	}
	if err := validateButtonFields("Site", "", ""); err == nil {
		t.Fatal("botão sem URL precisa ser recusado")
	}
	if err := validateButtonFields(strings.Repeat("a", 65), "https://example.com", ""); err == nil {
		t.Fatal("nome longo precisa ser recusado")
	}
	if err := validateButtonFields("Site", "https://example.com", "rainbow"); err == nil {
		t.Fatal("style fora da allowlist precisa ser recusado")
	}
}

func TestValidateCaptionAndCode(t *testing.T) {
	if err := validateCaptionText(strings.Repeat("a", maxCaptionRunes+1)); err == nil {
		t.Fatal("legenda acima do teto precisa ser recusada")
	}
	if err := validateCode("  "); err == nil {
		t.Fatal("code vazio precisa ser recusado")
	}
	if err := validateCode(strings.Repeat("a", maxCodeRunes+1)); err == nil {
		t.Fatal("code longo precisa ser recusado")
	}
}

func TestLayoutButtonCount(t *testing.T) {
	layout := [][]int{{1, 2}, {}, {3}}
	if got := layoutButtonCount(layout); got != 3 {
		t.Fatalf("layoutButtonCount = %d, want 3", got)
	}
}

// Janela overnight 22:00–06:00: 23h e 03h estão dentro; 12h empurra
// para as 22h do mesmo dia (antes empurrava para o dia seguinte).
func TestAdjustToWindowOvernight(t *testing.T) {
	tz := utils.BrazilTZ()
	at := func(hour int) time.Time {
		return time.Date(2026, 12, 14, hour, 0, 0, 0, tz)
	}
	if got := adjustToWindow(at(23), "22:00", "06:00"); !got.Equal(at(23)) {
		t.Fatalf("23h dentro da janela overnight: got %v", got)
	}
	if got := adjustToWindow(at(3), "22:00", "06:00"); !got.Equal(at(3)) {
		t.Fatalf("03h dentro da janela overnight: got %v", got)
	}
	if got := adjustToWindow(at(12), "22:00", "06:00"); !got.Equal(at(22)) {
		t.Fatalf("12h fora: esperado 22h do mesmo dia, got %v", got)
	}
}

func TestAdjustToWindowNormal(t *testing.T) {
	tz := utils.BrazilTZ()
	at := func(day, hour int) time.Time {
		return time.Date(2026, 12, day, hour, 0, 0, 0, tz)
	}
	if got := adjustToWindow(at(14, 7), "08:00", "18:00"); !got.Equal(at(14, 8)) {
		t.Fatalf("antes da janela: got %v", got)
	}
	if got := adjustToWindow(at(14, 19), "08:00", "18:00"); !got.Equal(at(15, 8)) {
		t.Fatalf("depois da janela: got %v", got)
	}
	if got := adjustToWindow(at(14, 10), "08:00", "18:00"); !got.Equal(at(14, 10)) {
		t.Fatalf("dentro da janela: got %v", got)
	}
}
