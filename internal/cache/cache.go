package cache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Service struct {
	// clientFn permite injetar o cliente Redis (testes com miniredis);
	// nil usa o singleton de GetRedisClient.
	clientFn func() *redis.Client
}

func NewService() *Service {
	GetRedisClient()
	return &Service{}
}

// NewServiceWithClient cria o Service com um cliente Redis fixo
// (útil para testes com miniredis; nil = sem Redis, só L1).
func NewServiceWithClient(client *redis.Client) *Service {
	return &Service{clientFn: func() *redis.Client { return client }}
}

func (s *Service) client() *redis.Client {
	if s != nil && s.clientFn != nil {
		return s.clientFn()
	}
	return GetRedisClient()
}

func (s *Service) CreateSession(ctx context.Context, payload ChannelPayload) (*Session, error) {
	client := GetRedisClient()

	key, err := generateSessionKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate session key: %w", err)
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	err = client.Set(ctx, key, data, 10*time.Minute).Err()
	if err != nil {
		return nil, fmt.Errorf("failed to store in cache: %w", err)
	}

	return &Session{
		Key:     key,
		Payload: payload,
	}, nil
}

func (s *Service) GetSession(ctx context.Context, key string) (*ChannelPayload, error) {
	client := GetRedisClient()

	data, err := client.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, fmt.Errorf("session not found or expired")
		}
		return nil, fmt.Errorf("failed to get from cache: %w", err)
	}

	var payload ChannelPayload
	err = json.Unmarshal([]byte(data), &payload)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	return &payload, nil
}

func (s *Service) Get(ctx context.Context, key string, dest interface{}) error {
	// 1. Tenta L1 (Local)
	if val, found := localCache.Get(key); found {
		if data, ok := val.([]byte); ok {
			return json.Unmarshal(data, dest)
		}
	}

	client := GetRedisClient()
	if client == nil {
		return fmt.Errorf("redis unavailable")
	}

	data, err := client.Get(ctx, key).Result()
	if err != nil {
		if err == redis.Nil {
			return fmt.Errorf("cache miss")
		}
		return fmt.Errorf("failed to get from cache: %w", err)
	}

	// Salva no L1 para a próxima (serializado para manter consistência no Get genérico)
	localCache.Set(key, []byte(data), 5*time.Minute)

	err = json.Unmarshal([]byte(data), dest)
	if err != nil {
		return fmt.Errorf("failed to unmarshal value: %w", err)
	}

	return nil
}

func (s *Service) Delete(ctx context.Context, key string) error {
	localCache.Delete(key)
	client := GetRedisClient()
	if client == nil {
		return nil
	}
	return client.Del(ctx, key).Err()
}

func (s *Service) Set(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	client := GetRedisClient()
	if client == nil {
		return fmt.Errorf("redis unavailable")
	}

	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal value: %w", err)
	}

	// Salva no L1 também para consistência
	localCache.Set(key, data, expiration)

	return client.Set(ctx, key, data, expiration).Err()
}

func generateSessionKey() (string, error) {
	bytes := make([]byte, 16)
	_, err := rand.Read(bytes)
	if err != nil {
		return "", err
	}

	return hex.EncodeToString(bytes), nil
}
