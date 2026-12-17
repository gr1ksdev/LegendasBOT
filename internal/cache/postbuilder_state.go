package cache

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/redis/go-redis/v9"
)

// ### POST BUILDER ### \\

func (s *Service) SetPostBuilderState(ctx context.Context, userID int64, state PostBuilderState) error {
	client := GetRedisClient()

	key := fmt.Sprintf("post_builder:%d", userID)
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return client.Set(ctx, key, data, 60*time.Minute).Err()
}

func (s *Service) GetPostBuilderState(ctx context.Context, userID int64) (*PostBuilderState, error) {
	client := GetRedisClient()

	key := fmt.Sprintf("post_builder:%d", userID)
	data, err := client.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, err
	}

	var state PostBuilderState
	if err := json.Unmarshal([]byte(data), &state); err != nil {
		return nil, err
	}

	return &state, nil
}

func (s *Service) DeletePostBuilderState(ctx context.Context, userID int64) error {
	client := GetRedisClient()

	key := fmt.Sprintf("post_builder:%d", userID)
	return client.Del(ctx, key).Err()
}

func (s *Service) SetScheduleState(ctx context.Context, userID int64, state ScheduleState) error {
	client := GetRedisClient()
	key := fmt.Sprintf("schedule_state:%d", userID)
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return client.Set(ctx, key, data, 10*time.Minute).Err()
}

func (s *Service) GetScheduleState(ctx context.Context, userID int64) (*ScheduleState, error) {
	client := GetRedisClient()
	key := fmt.Sprintf("schedule_state:%d", userID)
	data, err := client.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, err
	}
	var state ScheduleState
	if err := json.Unmarshal([]byte(data), &state); err != nil {
		return nil, err
	}
	return &state, nil
}

func (s *Service) DeleteScheduleState(ctx context.Context, userID int64) error {
	client := GetRedisClient()
	key := fmt.Sprintf("schedule_state:%d", userID)
	return client.Del(ctx, key).Err()
}

// SavePostBuilderSession grava a sessão com id aleatório de 16
// chars (~95 bits; os 8 antigos eram ~47 e o código é bearer no
// inline). SET NX com retry: colisão nunca sobrescreve a sessão
// de outro post.
func (s *Service) SavePostBuilderSession(ctx context.Context, state PostBuilderState) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		id := generateShortID(16)
		created, err := s.SetPostBuilderSessionNX(ctx, id, state, 24*time.Hour)
		if err != nil {
			return "", err
		}
		if created {
			return id, nil
		}
	}
	return "", fmt.Errorf("não foi possível gerar código único para a sessão")
}

// SetPostBuilderSessionNX grava só se o id estiver livre.
func (s *Service) SetPostBuilderSessionNX(ctx context.Context, id string, state PostBuilderState, expiration time.Duration) (bool, error) {
	client := s.client()
	if client == nil {
		return false, redis.Nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	return client.SetNX(ctx, fmt.Sprintf("pb_session:%s", id), data, expiration).Result()
}

func (s *Service) SetPostBuilderSession(ctx context.Context, id string, state PostBuilderState, expiration time.Duration) error {
	client := s.client()
	if client == nil {
		return redis.Nil
	}
	key := fmt.Sprintf("pb_session:%s", id)

	data, err := json.Marshal(state)
	if err != nil {
		return err
	}

	return client.Set(ctx, key, data, expiration).Err()
}

func (s *Service) DeletePostBuilderSession(ctx context.Context, id string) error {
	client := s.client()
	if client == nil {
		return redis.Nil
	}
	key := fmt.Sprintf("pb_session:%s", id)
	return client.Del(ctx, key).Err()
}

func (s *Service) GetPostBuilderSession(ctx context.Context, id string) (*PostBuilderState, error) {
	client := s.client()
	if client == nil {
		return nil, redis.Nil
	}

	key := fmt.Sprintf("pb_session:%s", id)
	data, err := client.Get(ctx, key).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, err
	}

	var state PostBuilderState
	if err := json.Unmarshal([]byte(data), &state); err != nil {
		return nil, err
	}

	return &state, nil
}

func generateShortID(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		num, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			randByte := make([]byte, 1)
			_, _ = rand.Read(randByte)
			b[i] = charset[int(randByte[0])%len(charset)]
			continue
		}
		b[i] = charset[num.Int64()]
	}
	return string(b)
}
