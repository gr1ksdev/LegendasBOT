package services

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

// Tetos por usuário/canal (auditoria Pacote 2): sem teto, captions,
// botões e templates cresciam sem limite por conta comum. Valores
// generosos para uso legítimo, baixos o bastante para abuso não
// inflar banco/backup nem quebrar o envio no Telegram.
const (
	maxButtonsPerChannel        = 100
	maxButtonsPerCaption        = 100
	maxCustomCaptionsPerChannel = 200
	maxCaptionTemplatesPerUser  = 100
	maxPostTemplatesPerUser     = 200
	maxButtonsPerTemplate       = 100

	maxCaptionRunes    = 4096 // teto de mensagem do Telegram
	maxButtonNameRunes = 64
	maxButtonURLBytes  = 2048
	maxCodeRunes       = 64
	maxTemplateDataLen = 256 << 10
)

func validateCaptionText(caption string) error {
	if utf8.RuneCountInString(caption) > maxCaptionRunes {
		return errors.BadRequest(fmt.Sprintf("Legenda muito longa (máximo %d caracteres)", maxCaptionRunes))
	}
	return nil
}

func validateCode(code string) error {
	if strings.TrimSpace(code) == "" {
		return errors.BadRequest("Código é obrigatório")
	}
	if utf8.RuneCountInString(code) > maxCodeRunes {
		return errors.BadRequest(fmt.Sprintf("Código muito longo (máximo %d caracteres)", maxCodeRunes))
	}
	return nil
}

func validateButtonFields(name, url, style string) error {
	if strings.TrimSpace(name) == "" {
		return errors.BadRequest("O nome do botão é obrigatório")
	}
	if utf8.RuneCountInString(name) > maxButtonNameRunes {
		return errors.BadRequest("Nome do botão muito longo")
	}
	// Botão sem URL quebra o envio inteiro no Telegram: recusar na
	// escrita em vez de falhar em massa no post.
	if strings.TrimSpace(url) == "" {
		return errors.BadRequest("A URL do botão é obrigatória")
	}
	if len(url) > maxButtonURLBytes {
		return errors.BadRequest("URL do botão muito longa")
	}
	// Destino válido: URL http/https, t.me ou @username (mín. 5
	// caracteres) — validação central em utils.NormalizeButtonURL.
	if !utils.IsValidButtonURL(url) {
		return errors.BadRequest("URL inválida: use um link http/https ou @username com pelo menos 5 caracteres")
	}
	switch style {
	case "", "primary", "success", "danger":
	default:
		return errors.BadRequest("Estilo de botão inválido")
	}
	return nil
}

func layoutButtonCount[T any](layout [][]T) int {
	total := 0
	for _, row := range layout {
		total += len(row)
	}
	return total
}
