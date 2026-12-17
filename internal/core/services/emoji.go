package services

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// ── Emoji Service ──

type EmojiService struct {
	repo   *repositories.EmojiRepository
	bot    *telego.Bot
	client *http.Client
	// downloadMu: um mutex por emojiID com refcount — a entrada sai
	// do mapa quando ninguém mais espera, sem crescer com o histórico.
	downloadMu sync.Map // map[string]*emojiDownloadLock
}

type emojiDownloadLock struct {
	mu   sync.Mutex
	refs int
}

var emojiDownloadMuGuard sync.Mutex

// lockEmojiDownload trava o download do emoji e devolve o unlock que
// também limpa a entrada do mapa quando o último interessado sai.
func (s *EmojiService) lockEmojiDownload(emojiID string) func() {
	emojiDownloadMuGuard.Lock()
	value, _ := s.downloadMu.LoadOrStore(emojiID, &emojiDownloadLock{})
	lock := value.(*emojiDownloadLock)
	lock.refs++
	emojiDownloadMuGuard.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		emojiDownloadMuGuard.Lock()
		lock.refs--
		if lock.refs == 0 {
			s.downloadMu.Delete(emojiID)
		}
		emojiDownloadMuGuard.Unlock()
	}
}

func NewEmojiService(repo *repositories.EmojiRepository, bot *telego.Bot) *EmojiService {
	return &EmojiService{
		repo: repo,
		bot:  bot,
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

const maxEmojiSize = 5 * 1024 * 1024 // 5MB limit per emoji

// Tetos de abuso (auditoria Pacote 2): GET /api/emoji/:id autoconcedia
// acesso e disparava download de até 5 MB por ID arbitrário, sem teto.
const (
	maxEmojiAccessPerUser = 500
	maxEmojiIDsPerText    = 50
)

// Regex para extrair emoji-ids de texto HTML
var tgEmojiRe = regexp.MustCompile(`<tg-emoji\s+emoji-id="(\d+)"`)

// ExtractEmojiIDs extrai todos os emoji-ids únicos de um texto HTML.
func (s *EmojiService) ExtractEmojiIDs(text string) []string {
	matches := tgEmojiRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		id := m[1]
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids
}

// TextContainsEmoji verifica rapidamente se um texto tem tags tg-emoji.
func (s *EmojiService) TextContainsEmoji(text string) bool {
	return tgEmojiRe.MatchString(text)
}

// FetchForUser é o método principal para o endpoint público.
// Concede acesso ao usuário, baixa via Bot API se não existir, e retorna o emoji.
func (s *EmojiService) FetchForUser(ctx context.Context, userID int64, emojiID string) (*models.CustomEmoji, error) {
	// 1. Teto por usuário atômico (lock + contagem + concessão
	// na mesma transação): count-then-grant solto estourava o
	// teto sob concorrência.
	granted, err := s.repo.GrantAccessIfUnderLimit(ctx, userID, emojiID, maxEmojiAccessPerUser)
	if err != nil {
		return nil, fmt.Errorf("grant access: %w", err)
	}
	if !granted {
		return nil, fmt.Errorf("limite de emojis por usuário atingido (%d)", maxEmojiAccessPerUser)
	}

	// 2. Busca no banco
	emoji, err := s.repo.GetEmoji(ctx, emojiID)
	if err != nil {
		return nil, fmt.Errorf("get emoji: %w", err)
	}
	if emoji != nil {
		s.repo.TouchEmoji(ctx, emojiID, time.Now().UTC())
		return emoji, nil
	}

	// 3. Não existe — baixar via Bot API com mutex por emojiID
	unlock := s.lockEmojiDownload(emojiID)
	defer unlock()

	existing, _ := s.repo.GetEmoji(ctx, emojiID)
	if existing != nil {
		s.repo.TouchEmoji(ctx, emojiID, time.Now().UTC())
		return existing, nil
	}

	download, err := s.downloadAndSave(ctx, emojiID)
	if err != nil {
		return nil, fmt.Errorf("download emoji %s: %w", emojiID, err)
	}

	return download, nil
}

// emojiDownloadSem limita downloads em background simultâneos
// (auditoria: EnsureEmojisForText disparava uma goroutine por emoji
// sem teto, furando também o teto de acesso por usuário).
var emojiDownloadSem = make(chan struct{}, 4)

// EnsureEmojisForText garante que todos os emojis mencionados no texto
// estejam baixados e que o usuário tenha acesso a eles. Respeita o
// mesmo teto de acesso do FetchForUser e limita os downloads em
// background (semáforo + mutex por emoji, sem baixar o mesmo 2x).
func (s *EmojiService) EnsureEmojisForText(ctx context.Context, userID int64, text string) error {
	ids := s.ExtractEmojiIDs(text)
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > maxEmojiIDsPerText {
		ids = ids[:maxEmojiIDsPerText]
	}

	for _, id := range ids {
		// Concessão atômica com teto (mesmo caminho do
		// FetchForUser); erro/teto só pula este emoji.
		granted, gerr := s.repo.GrantAccessIfUnderLimit(ctx, userID, id, maxEmojiAccessPerUser)
		if gerr != nil {
			logger.WarnCtx(ctx, "EMOJI", "GrantAccess error (user=%d, emoji=%s): %v", userID, id, gerr)
			continue
		}
		if !granted {
			continue
		}

		existing, err := s.repo.GetEmoji(ctx, id)
		if err != nil {
			logger.WarnCtx(ctx, "EMOJI", "GetEmoji error (emoji=%s): %v", id, err)
			continue
		}
		if existing != nil {
			continue
		}

		// Download em background, com teto de concorrência; se o
		// semáforo estiver cheio, o emoji baixa sob demanda depois
		// (FetchForUser) em vez de empilhar goroutines.
		select {
		case emojiDownloadSem <- struct{}{}:
		default:
			continue
		}
		go func(eid string) {
			defer func() { <-emojiDownloadSem }()
			unlock := s.lockEmojiDownload(eid)
			defer unlock()
			bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			if existing, _ := s.repo.GetEmoji(bgCtx, eid); existing != nil {
				return
			}
			if _, err := s.downloadAndSave(bgCtx, eid); err != nil {
				logger.WarnCtx(ctx, "EMOJI", "Background download failed (emoji=%s): %s", eid, logger.RedactErr(err))
			} else {
				logger.InfoCtx(ctx, "EMOJI", "Downloaded emoji %s via Bot API", eid)
			}
		}(id)
	}

	return nil
}

// ListAccessedEmojiIDs retorna os IDs dos emojis que o usuário já usou,
// ordenados do mais recente para o mais antigo (último acesso primeiro).
func (s *EmojiService) ListAccessedEmojiIDs(ctx context.Context, userID int64) ([]string, error) {
	return s.repo.GetAccessedEmojiIDs(ctx, userID)
}

// ── Download via Bot API ──

// downloadAndSave baixa o emoji via BotAPI e salva no banco.
// Fluxo: getCustomEmojiStickers → getFile → download dos bytes
func (s *EmojiService) downloadAndSave(ctx context.Context, emojiID string) (*models.CustomEmoji, error) {
	// 1. Busca info do sticker via Bot API
	stickers, err := s.bot.GetCustomEmojiStickers(ctx, &telego.GetCustomEmojiStickersParams{
		CustomEmojiIDs: []string{emojiID},
	})
	if err != nil {
		return nil, fmt.Errorf("getCustomEmojiStickers: %w", err)
	}
	if len(stickers) == 0 {
		return nil, fmt.Errorf("no sticker found for emoji %s", emojiID)
	}

	sticker := stickers[0]

	// 2. Determinar o tipo de arquivo
	// is_video → .webm (video sticker)
	// is_animated → .tgs (Lottie animated)
	// neither → .webp (static)
	var ext string
	switch {
	case sticker.IsVideo:
		ext = ".webm"
	case sticker.IsAnimated:
		ext = ".tgs"
	default:
		ext = ".webp"
	}
	logger.InfoCtx(ctx, "EMOJI", "Emoji %s: type=%s animated=%v video=%v ext=%s",
		emojiID, sticker.Type, sticker.IsAnimated, sticker.IsVideo, ext)

	// 3. Obtém o file_path via getFile
	fileInfo, err := s.bot.GetFile(ctx, &telego.GetFileParams{
		FileID: sticker.FileID,
	})
	if err != nil {
		return nil, fmt.Errorf("getFile: %w", err)
	}
	if fileInfo == nil || fileInfo.FilePath == "" {
		return nil, fmt.Errorf("empty file path for emoji %s", emojiID)
	}

	// 4. Download dos bytes
	// URL: https://api.telegram.org/file/bot<token>/<file_path>
	data, err := s.downloadFile(ctx, fileInfo.FilePath)
	if err != nil {
		return nil, fmt.Errorf("download file: %w", err)
	}

	// 5. Salvar no banco
	now := time.Now().UTC()
	emoji := &models.CustomEmoji{
		EmojiID:        emojiID,
		FileData:       data,
		FileType:       ext,
		LastAccessedAt: &now,
	}

	if err := s.repo.UpsertEmoji(ctx, emoji); err != nil {
		return nil, fmt.Errorf("save emoji %s: %w", emojiID, err)
	}

	return emoji, nil
}

// downloadFile baixa o arquivo binário do Telegram.
func (s *EmojiService) downloadFile(ctx context.Context, filePath string) ([]byte, error) {
	// Usamos a URL pública: https://api.telegram.org/file/bot<token>/<file_path>
	// Logar apenas o filePath, nunca a URL completa (que contém o token)
	logger.InfoCtx(ctx, "EMOJI", "Baixando arquivo: %s", filePath)

	url := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", s.bot.Token(), filePath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("montar download do Telegram: %s", logger.RedactErr(err))
	}

	// User-Agent realista para evitar bloqueios
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; TelegramBot)")

	resp, err := s.client.Do(req)
	if err != nil {
		// A11: o erro de transporte carrega a URL com o token do
		// bot; sanitiza na origem para nenhum log/resposta vazar.
		return nil, fmt.Errorf("download do Telegram: %s", logger.RedactErr(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d ao baixar arquivo", resp.StatusCode)
	}

	if resp.ContentLength > maxEmojiSize {
		return nil, fmt.Errorf("arquivo de emoji excede %d bytes", maxEmojiSize)
	}
	limited := io.LimitReader(resp.Body, maxEmojiSize+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxEmojiSize {
		return nil, fmt.Errorf("arquivo de emoji excede %d bytes", maxEmojiSize)
	}

	return data, nil
}
