package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// A chave é versionada porque o payload é o JSON do model Channel:
// v3 = models sem tags json (Frente C, campos com nome Go). Entradas
// v2 de deploy anterior são ignoradas e expiram sozinhas (TTL 1h).
func channelCacheKey(channelID int64) string {
	return fmt.Sprintf("channel:v3:%d", channelID)
}

func (s *Service) GetChannel(ctx context.Context, channelID int64) (*models.Channel, error) {
	key := channelCacheKey(channelID)

	// 1. Tenta L1
	if val, found := localCache.Get(key); found {
		if channel, ok := val.(*models.Channel); ok {
			data, err := json.Marshal(channel)
			if err == nil {
				var copyChannel models.Channel
				if err := json.Unmarshal(data, &copyChannel); err == nil {
					return &copyChannel, nil
				}
			}
		}
	}

	// 2. Tenta L2 (Redis)
	var channel models.Channel
	err := s.Get(ctx, key, &channel)
	if err == nil {
		// Salva no L1 como objeto real para velocidade máxima
		localCache.Set(key, &channel, 5*time.Minute)
		return &channel, nil
	}

	return nil, err
}

func (s *Service) SetChannel(ctx context.Context, channel *models.Channel) error {
	key := channelCacheKey(channel.ID)
	// Salva no L1
	localCache.Set(key, channel, 5*time.Minute)
	// Salva no L2 (Redis)
	return s.Set(ctx, key, channel, 1*time.Hour)
}

func (s *Service) InvalidateChannel(ctx context.Context, channelID int64) error {
	key := channelCacheKey(channelID)
	localCache.Delete(key)

	client := GetRedisClient()
	if client != nil {
		client.Del(ctx, key)
	}

	// Também limpa o debounce de atualização
	updateKey := fmt.Sprintf("last_update:channel:%d", channelID)
	if client != nil {
		return client.Del(ctx, updateKey).Err()
	}
	return nil
}

type CachedChannelPhoto struct {
	Data        []byte `json:"data"`
	ContentType string `json:"content_type"`
	ETag        string `json:"etag"`
}

func (s *Service) GetChannelPhoto(ctx context.Context, channelID int64) (*CachedChannelPhoto, error) {
	key := fmt.Sprintf("channel:photo:v1:%d", channelID)

	// 1. Tenta L1 (Memória local)
	if val, found := localCache.Get(key); found {
		if photo, ok := val.(*CachedChannelPhoto); ok {
			return photo, nil
		}
	}

	// 2. Tenta L2 (Redis)
	client := GetRedisClient()
	if client == nil {
		return nil, fmt.Errorf("cache miss")
	}

	var photo CachedChannelPhoto
	err := s.Get(ctx, key, &photo)
	if err == nil {
		localCache.Set(key, &photo, 30*time.Minute)
		return &photo, nil
	}

	return nil, err
}

func (s *Service) SetChannelPhoto(ctx context.Context, channelID int64, photo *CachedChannelPhoto, ttl time.Duration) error {
	if photo == nil {
		return nil
	}
	key := fmt.Sprintf("channel:photo:v1:%d", channelID)
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	// Salva no L1
	localCache.Set(key, photo, 30*time.Minute)

	// Salva no L2 (Redis) se disponível
	client := GetRedisClient()
	if client == nil {
		return nil
	}
	return s.Set(ctx, key, photo, ttl)
}

func (s *Service) InvalidateChannelPhoto(ctx context.Context, channelID int64) error {
	key := fmt.Sprintf("channel:photo:v1:%d", channelID)
	localCache.Delete(key)
	// O file_id da foto vive também na info do chat: invalida junto
	// para não servir foto antiga pelo caminho do GetChat cacheado.
	localCache.Delete(chatInfoKey(channelID))

	client := GetRedisClient()
	if client != nil {
		return client.Del(ctx, key, chatInfoKey(channelID)).Err()
	}
	return nil
}

// ### CHANNEL UPDATE DEBOUNCE ### \\

func (s *Service) SetLastChannelUpdate(ctx context.Context, channelID int64) error {
	client := GetRedisClient()
	key := fmt.Sprintf("last_update:channel:%d", channelID)
	// Cache por 1 hora para evitar chamadas excessivas ao GetChat
	return client.Set(ctx, key, time.Now().Unix(), 60*time.Minute).Err()
}

func (s *Service) ShouldUpdateChannel(ctx context.Context, channelID int64) bool {
	client := GetRedisClient()
	key := fmt.Sprintf("last_update:channel:%d", channelID)
	exists, err := client.Exists(ctx, key).Result()
	if err != nil {
		return true // Na dúvida, atualiza
	}
	return exists == 0
}

// ### CHAT INFO (GetChat) ### \\
//
// Info pública do canal vinda do GetChat (título, username, foto),
// cacheada por minutos para o dashboard/API não bater na Bot API a
// cada abertura. Fail-open: Redis fora = miss e o chamador busca no
// Telegram como antes. Permissão/admin em tempo real NÃO passa por
// aqui — GetChatMember/GetChatAdministrators continuam diretos.

const chatInfoTTL = 5 * time.Minute

// CachedChatInfo é o recorte do GetChat que os caminhos de
// dashboard/API consomem. HasPhoto=false é cache negativo legítimo
// (GetChat respondeu, canal sem foto) — erro do GetChat não é cacheado.
type CachedChatInfo struct {
	ID               int64  `json:"id"`
	Title            string `json:"title,omitempty"`
	Username         string `json:"username,omitempty"`
	Type             string `json:"type,omitempty"`
	HasPhoto         bool   `json:"has_photo"`
	PhotoBigFileID   string `json:"photo_big_file_id,omitempty"`
	PhotoSmallFileID string `json:"photo_small_file_id,omitempty"`
}

func chatInfoKey(channelID int64) string {
	return fmt.Sprintf("channel:info:v1:%d", channelID)
}

func (s *Service) GetChatInfo(ctx context.Context, channelID int64) (*CachedChatInfo, error) {
	key := chatInfoKey(channelID)

	if val, found := localCache.Get(key); found {
		if info, ok := val.(*CachedChatInfo); ok {
			return info, nil
		}
	}

	client := s.client()
	if client == nil {
		return nil, fmt.Errorf("cache miss")
	}
	raw, err := client.Get(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	var info CachedChatInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return nil, err
	}
	localCache.Set(key, &info, chatInfoTTL)
	return &info, nil
}

// SetChatInfo grava no L1 sempre e no Redis se disponível. O erro do
// Redis é devolvido para log, mas o chamador deve ignorar (fail-open).
func (s *Service) SetChatInfo(ctx context.Context, info *CachedChatInfo) error {
	if info == nil {
		return nil
	}
	key := chatInfoKey(info.ID)
	localCache.Set(key, info, chatInfoTTL)

	client := s.client()
	if client == nil {
		return nil
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return client.Set(ctx, key, raw, chatInfoTTL).Err()
}

func (s *Service) InvalidateChatInfo(ctx context.Context, channelID int64) error {
	key := chatInfoKey(channelID)
	localCache.Delete(key)
	client := s.client()
	if client == nil {
		return nil
	}
	return client.Del(ctx, key).Err()
}
