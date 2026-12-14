package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

func (s *Service) GetChannel(ctx context.Context, channelID int64) (*models.Channel, error) {
	key := fmt.Sprintf("channel:v2:%d", channelID)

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
	key := fmt.Sprintf("channel:v2:%d", channel.ID)
	// Salva no L1
	localCache.Set(key, channel, 5*time.Minute)
	// Salva no L2 (Redis)
	return s.Set(ctx, key, channel, 1*time.Hour)
}

func (s *Service) InvalidateChannel(ctx context.Context, channelID int64) error {
	key := fmt.Sprintf("channel:v2:%d", channelID)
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

	client := GetRedisClient()
	if client != nil {
		return client.Del(ctx, key).Err()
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
