package channelpost

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Falha final do channelPost: payload da dead-letter expõe
// last_error/failed_at.
func TestChannelPostDeadLetterPayloadLastErrorFailedAt(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	job := testJob(-1001, 1)
	job.ID = "job-dead"
	job.Attempts = q.maxAttempts - 1
	rawBytes, _ := json.Marshal(job)
	raw := string(rawBytes)
	if err := client.RPush(ctx, ChannelPostProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}
	q.handleFailure(ctx, client, raw, job, nil, errors.New("pipeline quebrou"))

	deadRaw, err := client.LIndex(ctx, ChannelPostDeadKey, 0).Result()
	if err != nil {
		t.Fatalf("lindex dead: %v", err)
	}
	var dead channelPostJob
	if err := json.Unmarshal([]byte(deadRaw), &dead); err != nil {
		t.Fatalf("payload ilegível: %v", err)
	}
	if dead.LastError != "pipeline quebrou" || dead.FailedAt == nil {
		t.Fatalf("payload sem last_error/failed_at: %+v", dead)
	}
	if !strings.Contains(deadRaw, `"last_error"`) || !strings.Contains(deadRaw, `"failed_at"`) {
		t.Fatalf("payload cru sem last_error/failed_at: %s", deadRaw)
	}
}
