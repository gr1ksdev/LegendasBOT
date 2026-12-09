package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// PendingAdd é um canal aguardando confirmação de vínculo.
type PendingAdd struct {
	ChannelID int64  `json:"channelId"`
	OwnerID   int64  `json:"ownerId"`
	Title     string `json:"title"`
	Username  string `json:"username"`
}

// Sessions guarda estados temporários de conversa no Redis.
type Sessions struct {
	client *redis.Client
	ttl    time.Duration
}

// NewSessions cria o armazenamento de sessões com TTL padrão de 10 minutos.
func NewSessions(client *redis.Client, ttl time.Duration) *Sessions {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &Sessions{client: client, ttl: ttl}
}

func addKey(channelID int64) string {
	return fmt.Sprintf("tg:add:%d", channelID)
}

// SetPendingAdd registra um canal aguardando confirmação.
func (s *Sessions) SetPendingAdd(ctx context.Context, channelID int64, p PendingAdd) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, addKey(channelID), raw, s.ttl).Err()
}

// TakePendingAdd recupera e apaga a sessão (uso único).
func (s *Sessions) TakePendingAdd(ctx context.Context, channelID int64) (PendingAdd, bool) {
	var p PendingAdd
	raw, err := s.client.GetDel(ctx, addKey(channelID)).Bytes()
	if err != nil {
		return p, false
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, false
	}
	return p, true
}
