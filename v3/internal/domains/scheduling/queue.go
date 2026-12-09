package scheduling

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisQueue é a fila de prioridade em Redis ZSET.
type RedisQueue struct {
	client *redis.Client
	key    string
}

// NewRedisQueue cria a fila.
func NewRedisQueue(client *redis.Client, key string) *RedisQueue {
	return &RedisQueue{client: client, key: key}
}

func (q *RedisQueue) Add(ctx context.Context, id string, at time.Time) error {
	return q.client.ZAdd(ctx, q.key, redis.Z{Score: float64(at.Unix()), Member: id}).Err()
}

func (q *RedisQueue) Remove(ctx context.Context, id string) error {
	return q.client.ZRem(ctx, q.key, id).Err()
}

func (q *RedisQueue) Due(ctx context.Context, now time.Time, limit int) ([]string, error) {
	return q.client.ZRangeByScore(ctx, q.key, &redis.ZRangeBy{
		Min:   "-inf",
		Max:   fmt.Sprint(now.Unix()),
		Count: int64(limit),
	}).Result()
}

func (q *RedisQueue) Clear(ctx context.Context) error {
	return q.client.Del(ctx, q.key).Err()
}

func (q *RedisQueue) Size(ctx context.Context) (int64, error) {
	return q.client.ZCard(ctx, q.key).Result()
}

// MemoryQueue é uma fila em memória para testes.
type MemoryQueue struct {
	mu   sync.Mutex
	data map[string]time.Time
}

// NewMemoryQueue cria a fila em memória.
func NewMemoryQueue() *MemoryQueue {
	return &MemoryQueue{data: map[string]time.Time{}}
}

func (q *MemoryQueue) Add(_ context.Context, id string, at time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.data[id] = at
	return nil
}

func (q *MemoryQueue) Remove(_ context.Context, id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.data, id)
	return nil
}

func (q *MemoryQueue) Due(_ context.Context, now time.Time, limit int) ([]string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	type item struct {
		id string
		at time.Time
	}
	var due []item
	for id, at := range q.data {
		if !at.After(now) {
			due = append(due, item{id, at})
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })

	out := make([]string, 0, len(due))
	for _, d := range due {
		if len(out) == limit {
			break
		}
		out = append(out, d.id)
	}
	return out, nil
}

func (q *MemoryQueue) Clear(context.Context) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.data = map[string]time.Time{}
	return nil
}

func (q *MemoryQueue) Size(context.Context) (int64, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return int64(len(q.data)), nil
}
