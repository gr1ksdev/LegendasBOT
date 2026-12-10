package mtproto

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/gotd/log"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
)

// SessionProvider fornece a sessão MTProto descriptografada de um usuário.
type SessionProvider interface {
	// SessionAndID devolve (nil, "", nil) quando não há conta conectada.
	SessionAndID(ctx context.Context, userID int64) (sessionData []byte, accountID string, err error)
}

// AccessHashProvider cacheia o access_hash de canais (opcional; nil resolve
// sempre em tempo de execução).
type AccessHashProvider interface {
	GetAccessHash(ctx context.Context, accountID string, channelID int64) (int64, error)
	UpdateAccessHash(ctx context.Context, accountID string, channelID int64, accessHash int64) error
}

// InlineKeyboardButton é um botão inline genérico.
type InlineKeyboardButton struct {
	Text         string
	URL          string
	CallbackData string
}

// InlineKeyboardMarkup é o teclado inline genérico.
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton
}

// EditRequest agrupa uma edição de mensagem.
type EditRequest struct {
	ChatID             int64
	MessageID          int
	Text               string
	EntitiesJSON       string
	Keyboard           *InlineKeyboardMarkup
	DisableLinkPreview bool
}

// SendRequest agrupa um envio de mensagem.
type SendRequest struct {
	ChatID       int64
	Text         string
	EntitiesJSON string
	Keyboard     *InlineKeyboardMarkup
}

// Executor executa operações no Telegram via MTProto usando contas conectadas.
type Executor struct {
	appID        int
	appHash      string
	sessions     SessionProvider
	accessHashes AccessHashProvider
	log          *zap.Logger
}

// NewExecutor cria o executor.
func NewExecutor(appID int, appHash string, sessions SessionProvider, accessHashes AccessHashProvider, log *zap.Logger) *Executor {
	if log == nil {
		log = zap.NewNop()
	}
	return &Executor{appID: appID, appHash: appHash, sessions: sessions, accessHashes: accessHashes, log: log}
}

// ephemeralSession implementa telegram.SessionStorage em memória.
type ephemeralSession struct {
	data []byte
}

func (e *ephemeralSession) LoadSession(context.Context) ([]byte, error) {
	if len(e.data) == 0 {
		return nil, fmt.Errorf("sem sessão")
	}
	return e.data, nil
}

func (e *ephemeralSession) StoreSession(_ context.Context, data []byte) error {
	e.data = data
	return nil
}

// WithSession roda fn num cliente MTProto usando a sessão informada.
func (e *Executor) WithSession(ctx context.Context, sessionData []byte, accountID string, fn func(ctx context.Context, api *tg.Client, accountID string) error) error {
	if len(sessionData) == 0 {
		return fmt.Errorf("sem sessão MTProto")
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	client := telegram.NewClient(e.appID, e.appHash, telegram.Options{
		Logger:         log.Nop,
		SessionStorage: &ephemeralSession{data: sessionData},
	})

	return client.Run(ctx, func(ctx context.Context) error {
		return fn(ctx, client.API(), accountID)
	})
}

// withClient carrega a sessão do usuário e roda fn.
func (e *Executor) withClient(ctx context.Context, userID int64, fn func(ctx context.Context, api *tg.Client, accountID string) error) error {
	sessionData, accountID, err := e.sessions.SessionAndID(ctx, userID)
	if err != nil {
		return fmt.Errorf("carregar sessão: %w", err)
	}
	if len(sessionData) == 0 {
		return fmt.Errorf("nenhuma conta conectada para o usuário %d", userID)
	}
	return e.WithSession(ctx, sessionData, accountID, fn)
}

// botAPIToMTProtoChannelID converte o ID da Bot API (-100XXXXXXXXXX) para o
// ID do MTProto.
func botAPIToMTProtoChannelID(chatID int64) int64 {
	if chatID < -1000000000000 {
		return -chatID - 1000000000000
	}
	return chatID
}

// resolvePeer monta o InputPeerChannel, usando o cache de access_hash quando
// disponível e resolvendo via channels.getChannels quando necessário.
func (e *Executor) resolvePeer(ctx context.Context, api *tg.Client, accountID string, chatID int64) (tg.InputPeerClass, error) {
	mtprotoID := botAPIToMTProtoChannelID(chatID)

	var accessHash int64
	if e.accessHashes != nil {
		h, err := e.accessHashes.GetAccessHash(ctx, accountID, chatID)
		if err != nil {
			return nil, fmt.Errorf("access hash: %w", err)
		}
		accessHash = h
	}

	if accessHash == 0 {
		result, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{
			&tg.InputChannel{ChannelID: mtprotoID, AccessHash: 0},
		})
		if err == nil {
			for _, chat := range result.GetChats() {
				if ch, ok := chat.(*tg.Channel); ok && ch.ID == mtprotoID {
					accessHash = ch.AccessHash
					break
				}
			}
		} else {
			e.log.Warn("channels.getChannels falhou", zap.Int64("channel_id", mtprotoID), zap.Error(err))
		}

		if accessHash != 0 && e.accessHashes != nil {
			if err := e.accessHashes.UpdateAccessHash(ctx, accountID, chatID, accessHash); err != nil {
				e.log.Error("salvar access hash", zap.Error(err))
			}
		}
	}

	return &tg.InputPeerChannel{ChannelID: mtprotoID, AccessHash: accessHash}, nil
}

func randomID() int64 {
	var id int64
	_ = binary.Read(rand.Reader, binary.LittleEndian, &id)
	return id
}
