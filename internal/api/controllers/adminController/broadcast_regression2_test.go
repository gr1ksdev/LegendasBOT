package admincontroller

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// ALTO1: dispatch parcial (fila no teto no meio) NÃO grava conta
// final nem fecha o lote; retry com a mesma Idempotency-Key e o
// mesmo payload completa sem duplicar quem já entrou; payload
// divergente na mesma chave é 409.
func TestNoticePartialDispatchRetryCompletesAndDivergentPayload409(t *testing.T) {
	env := setupAdminTest(t)
	ctx := context.Background()

	// Fila a 1 job do teto: o primeiro destinatário entra, os
	// demais tomam ErrBroadcastQueueFull (dispatch parcial).
	pipe := env.redis.Pipeline()
	for i := 0; i < 49999; i++ {
		pipe.RPush(ctx, "broadcast:queue:v1", "dummy")
	}
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatal(err)
	}

	headers := map[string]string{"Idempotency-Key": "chave-parcial"}
	body := `{"message":"aviso","target":"users"}`
	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers)
	if w.Code == http.StatusOK {
		t.Fatalf("dispatch parcial deveria responder erro: %d (%s)", w.Code, w.Body.String())
	}
	broadcastID := noticeBroadcastID(testAdminID, "chave-parcial")
	var batch models.BroadcastBatch
	if err := env.db.Where("id = ?", broadcastID).First(&batch).Error; err != nil {
		t.Fatalf("lote não criado: %v", err)
	}
	if batch.Status != "dispatching" || batch.Enqueued != -1 || batch.FinishedAt != nil {
		t.Fatalf("dispatch parcial fechou/gravou conta final: %+v", batch)
	}
	if batch.DispatchFingerprint == "" {
		t.Fatal("fingerprint do dispatch não gravado")
	}

	// Payload divergente na mesma chave: 409, lote intacto.
	w = env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"outra mensagem","target":"users"}`, headers)
	if w.Code != http.StatusConflict {
		t.Fatalf("payload divergente: status = %d, quer 409 (%s)", w.Code, w.Body.String())
	}

	// Drena o dummy e retenta o MESMO payload: completa a conta
	// (3 usuários seed), sem duplicar o job que já tinha entrado
	// (seen dedupa pelo ID estável).
	if err := env.redis.Del(ctx, "broadcast:queue:v1").Err(); err != nil {
		t.Fatal(err)
	}
	w = env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers)
	if w.Code != http.StatusOK {
		t.Fatalf("retry deveria completar: %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Enqueued    int    `json:"enqueued"`
			BroadcastID string `json:"broadcastId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Enqueued != 3 || resp.Data.BroadcastID != broadcastID {
		t.Fatalf("retry = %+v, quer enqueued=3 no mesmo lote", resp.Data)
	}
	batch = models.BroadcastBatch{}
	if err := env.db.Where("id = ?", broadcastID).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Total != 3 || batch.Enqueued != 3 || batch.DispatchDiscarded != 0 || batch.Status != "running" {
		t.Fatalf("conta do lote após retry errada: %+v", batch)
	}
	// Na fila: só os 2 que faltavam (o primeiro já tinha entrado e
	// foi deduplicado pelo seen, mesmo com a lista limpa no teste
	// o hash seen guarda o ID).
	queued, err := env.redis.LLen(ctx, "broadcast:queue:v1").Result()
	if err != nil {
		t.Fatal(err)
	}
	if queued != 2 {
		t.Fatalf("fila = %d jobs, quer 2 (1 já tinha entrado no parcial)", queued)
	}

	// Repetir após sucesso: duplicado com broadcastId do lote;
	// divergente continua 409.
	w = env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers)
	if w.Code != http.StatusOK {
		t.Fatalf("duplicado: %d (%s)", w.Code, w.Body.String())
	}
	var dup struct {
		Data struct {
			BroadcastID string `json:"broadcastId"`
			Duplicate   bool   `json:"duplicate"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dup); err != nil {
		t.Fatal(err)
	}
	if !dup.Data.Duplicate || dup.Data.BroadcastID != broadcastID {
		t.Fatalf("duplicado = %+v", dup.Data)
	}
	w = env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"terceira","target":"users"}`, headers)
	if w.Code != http.StatusConflict {
		t.Fatalf("divergente após sucesso: status = %d, quer 409", w.Code)
	}
}

// BAIXO13: duplicate sem lote existente não inventa broadcastId;
// total/discarded fecham com duplicados e desconhecidos.
func TestNoticeDuplicateWithoutBatchAndTotalsWithDuplicates(t *testing.T) {
	env := setupAdminTest(t)
	ctx := context.Background()
	// Claim órfão no Redis (pedido em andamento em outra
	// instância, lote ainda não criado).
	key := "notice:idempotency:" + noticeIdempotencyDigest(testAdminID, "chave-orfa")
	if err := env.redis.Set(ctx, key, "token", time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"aviso","target":"users"}`, map[string]string{"Idempotency-Key": "chave-orfa"})
	if w.Code != http.StatusOK {
		t.Fatalf("duplicado órfão: %d (%s)", w.Code, w.Body.String())
	}
	var dup struct {
		Data struct {
			BroadcastID string `json:"broadcastId"`
			Duplicate   bool   `json:"duplicate"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dup); err != nil {
		t.Fatal(err)
	}
	if !dup.Data.Duplicate || dup.Data.BroadcastID != "" {
		t.Fatalf("duplicado sem lote inventou broadcastId: %+v", dup.Data)
	}

	// user_ids com duplicado e desconhecido: total=3, enqueued=1,
	// discarded=2.
	w = env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"aviso","target":"user_ids","targetIds":[3003,3003,9999]}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("notice user_ids: %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Enqueued    int    `json:"enqueued"`
			BroadcastID string `json:"broadcastId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var batch models.BroadcastBatch
	if err := env.db.Where("id = ?", resp.Data.BroadcastID).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if resp.Data.Enqueued != 1 || batch.Total != 3 || batch.Enqueued != 1 || batch.DispatchDiscarded != 2 {
		t.Fatalf("total/discarded inconsistentes: resp=%+v lote=%+v", resp.Data, batch)
	}
}

// MÉDIO6: canal inalcançável sai do broadcast em massa de canais.
func TestNoticeChannelsExcludesUnreachableChannel(t *testing.T) {
	env := setupAdminTest(t)
	marked := time.Now().Add(-time.Hour)
	if err := env.db.Create(&models.Channel{
		ID: -100888, Title: "Sem bot", OwnerID: testUserID, BroadcastUnreachableAt: &marked,
	}).Error; err != nil {
		t.Fatal(err)
	}
	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"aviso","target":"channels"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("notice channels: %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Enqueued    int    `json:"enqueued"`
			BroadcastID string `json:"broadcastId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// Seed tem 1 canal alcançável; o inalcançável ficou fora.
	var batch models.BroadcastBatch
	if err := env.db.Where("id = ?", resp.Data.BroadcastID).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if resp.Data.Enqueued != 1 || batch.Total != 2 || batch.DispatchDiscarded != 1 {
		t.Fatalf("canal inalcançável não excluído: resp=%+v lote=%+v", resp.Data, batch)
	}
}
