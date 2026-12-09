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

func selectedKey(userID int64) string { return fmt.Sprintf("tg:selected:%d", userID) }
func transferKey(userID int64) string { return fmt.Sprintf("tg:transfer:%d", userID) }

// SetSelectedChannel guarda o canal em configuração na conversa.
func (s *Sessions) SetSelectedChannel(ctx context.Context, userID, channelID int64) error {
	return s.client.Set(ctx, selectedKey(userID), channelID, s.ttl).Err()
}

// GetSelectedChannel devolve o canal em configuração.
func (s *Sessions) GetSelectedChannel(ctx context.Context, userID int64) (int64, bool) {
	id, err := s.client.Get(ctx, selectedKey(userID)).Int64()
	if err != nil {
		return 0, false
	}
	return id, true
}

// SetAwaitingTransfer marca que o próximo texto é o ID do novo dono.
func (s *Sessions) SetAwaitingTransfer(ctx context.Context, userID, channelID int64) error {
	return s.client.Set(ctx, transferKey(userID), channelID, s.ttl).Err()
}

// TakeAwaitingTransfer recupera e apaga a espera de ID (uso único).
func (s *Sessions) TakeAwaitingTransfer(ctx context.Context, userID int64) (int64, bool) {
	id, err := s.client.GetDel(ctx, transferKey(userID)).Int64()
	if err != nil {
		return 0, false
	}
	return id, true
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
