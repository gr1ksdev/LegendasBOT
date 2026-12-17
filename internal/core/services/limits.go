package services

import (
	stderrors "errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

// appErrorOrInternal preserva erro de cliente lançado dentro da
// transação de teto (ex.: limite atingido) em vez de virar 500.
func appErrorOrInternal(err error) error {
	var appErr *errors.AppError
	if stderrors.As(err, &appErr) {
		return appErr
	}
	return errors.Internal(err)
}

// layoutError traduz conflito de layout (botão inexistente, célula
// duplicada com omitido) para 409; resto é interno.
func layoutError(err error) error {
	if stderrors.Is(err, repositories.ErrLayoutConflict) {
		return errors.New(409, "Layout conflita com os botões atuais; recarregue e tente de novo")
	}
	return errors.Internal(err)
}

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

// triggerCodeRegex é o charset que o gatilho do pipeline reconhece
// (!codigo/#codigo): letras com acento, dígitos, hífen e
// underscore, começando e terminando em letra/dígito. Código fora
// disso era aceito na escrita e nunca disparava.
var triggerCodeRegex = regexp.MustCompile(`^[\p{L}\p{N}](?:[\p{L}\p{N}_-]*[\p{L}\p{N}])?$`)

// normalizeTriggerCode é a forma canônica do código: sem espaços,
// sem o '!'/'#' inicial se vier colado, minúsculas (o gatilho é
// case-insensitive; acento continua significativo).
func normalizeTriggerCode(code string) string {
	code = strings.TrimSpace(code)
	code = strings.TrimPrefix(code, "!")
	code = strings.TrimPrefix(code, "#")
	return strings.ToLower(strings.TrimSpace(code))
}

func validateCode(code string) error {
	normalized := normalizeTriggerCode(code)
	if normalized == "" {
		return errors.BadRequest("Código é obrigatório")
	}
	if utf8.RuneCountInString(normalized) > maxCodeRunes {
		return errors.BadRequest(fmt.Sprintf("Código muito longo (máximo %d caracteres)", maxCodeRunes))
	}
	if !triggerCodeRegex.MatchString(normalized) {
		return errors.BadRequest("Código inválido: use letras (com acento), números, hífen ou underscore, sem espaços")
	}
	return nil
}

// maxReactionButtons espelha o teto da tira no teclado
// (channelpost.MaxReactionButtons); callback_data "vote:"+emoji
// tem teto de 64 bytes no Telegram.
const maxReactionButtons = 8

// validateReactionsList confere a lista de reações separada por
// vírgula (canal e template): teto de botões, emoji sem letra/
// dígito e callback dentro dos 64 bytes. Devolve a forma canônica.
func validateReactionsList(reactions string) (string, error) {
	if strings.TrimSpace(reactions) == "" {
		return "", nil
	}
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(reactions, ",") {
		emoji := strings.TrimSpace(part)
		if emoji == "" || seen[emoji] {
			continue
		}
		if !strings.HasPrefix(emoji, "eid:") {
			for _, r := range emoji {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return "", errors.BadRequest("apenas emojis são permitidos como reações")
				}
			}
		}
		if len("vote:"+emoji) > 64 {
			return "", errors.BadRequest("Reação muito longa para o botão de voto")
		}
		seen[emoji] = true
		out = append(out, emoji)
	}
	if len(out) > maxReactionButtons {
		return "", errors.BadRequest(fmt.Sprintf("Máximo de %d reações por post", maxReactionButtons))
	}
	return strings.Join(out, ","), nil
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

// Tetos da grade de botões do Telegram: no máximo 8 botões por
// linha do teclado inline e 100 linhas (o total já é limitado a
// 100 botões). X/Y acima disso eram aceitos e o envio quebrava
// no Telegram (linha gigante / linhas vazias sem fim).
const (
	maxButtonGridX = 7
	maxButtonGridY = 99
)

// validateButtonCell confere uma célula da grade.
func validateButtonCell(x, y int) error {
	if x < 0 || y < 0 || x > maxButtonGridX || y > maxButtonGridY {
		return errors.BadRequest("Posição de botão inválida")
	}
	return nil
}
