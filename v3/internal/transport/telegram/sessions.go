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

// ClaimSession é um pedido de posse de canal aguardando confirmação.
type ClaimSession struct {
	ChannelID  int64 `json:"channelId"`
	OwnerID    int64 `json:"ownerId"`
	NewOwnerID int64 `json:"newOwnerId"`
}

func claimKey(key string) string {
	return "tg:claim:" + key
}

// SetClaim registra um pedido de posse.
func (s *Sessions) SetClaim(ctx context.Context, key string, c ClaimSession) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, claimKey(key), raw, s.ttl).Err()
}

// TakeClaim recupera e apaga o pedido de posse (uso único).
func (s *Sessions) TakeClaim(ctx context.Context, key string) (ClaimSession, bool) {
	var c ClaimSession
	raw, err := s.client.GetDel(ctx, claimKey(key)).Bytes()
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, false
	}
	return c, true
}
