package admincontroller

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Notice SEM exclusão automática também cria lote, responde
// broadcastId, exclui inalcançável do broadcast em massa e o
// GET /api/admin/broadcasts devolve o contrato do lote.
func TestNoticeCreatesBatchWithoutAutoDeleteAndListsBroadcasts(t *testing.T) {
	env := setupAdminTest(t)
	env.router.GET("/api/admin/broadcasts", NewAdminPanelController(env.deps).ListBroadcasts)

	// Usuário inalcançável (bloqueou o bot num broadcast anterior).
	unreachableAt := time.Now().Add(-time.Hour)
	if err := env.db.Create(&models.User{
		UserId: 4004, FirstName: "Bloqueou", BroadcastUnreachableAt: &unreachableAt,
	}).Error; err != nil {
		t.Fatal(err)
	}

	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID,
		`{"message":"aviso","target":"users"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("notice: status = %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Enqueued    int    `json:"enqueued"`
			BroadcastID string `json:"broadcastId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("resposta inválida: %v (%s)", err, w.Body.String())
	}
	// 3 seed alcançáveis; o inalcançável ficou fora.
	if resp.Data.Enqueued != 3 || resp.Data.BroadcastID == "" {
		t.Fatalf("resposta = %+v, quer enqueued=3 e broadcastId", resp.Data)
	}

	var batch models.BroadcastBatch
	if err := env.db.Where("id = ?", resp.Data.BroadcastID).First(&batch).Error; err != nil {
		t.Fatalf("lote não criado: %v", err)
	}
	if batch.Total != 4 || batch.Enqueued != 3 || batch.DispatchDiscarded != 1 ||
		batch.DeleteAfterMinutes != 0 || batch.Status != "running" || batch.Pending() != 3 {
		t.Fatalf("lote errado: %+v", batch)
	}

	// Log do enqueue intitulado enfileirado (não enviado).
	events := env.auditEvents(t, "broadcast_notice")
	if len(events) != 1 || !strings.Contains(events[0].Metadata, `"title":"Broadcast enfileirado"`) ||
		!strings.Contains(events[0].Metadata, `"status":"enqueued"`) {
		t.Fatalf("auditoria do enqueue sem título enfileirado: %+v", events)
	}

	w = env.do(http.MethodGet, "/api/admin/broadcasts?limit=20", testAdminID, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("broadcasts: status = %d (%s)", w.Code, w.Body.String())
	}
	var list struct {
		Data struct {
			Broadcasts []map[string]any `json:"broadcasts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("lista inválida: %v (%s)", err, w.Body.String())
	}
	if len(list.Data.Broadcasts) != 1 {
		t.Fatalf("broadcasts = %v, quer 1 lote", list.Data.Broadcasts)
	}
	got := list.Data.Broadcasts[0]
	wantKeys := []string{"id", "createdAt", "actorId", "target", "total", "enqueued",
		"sent", "failed", "unreachable", "discarded", "pending", "finishedAt",
		"status", "deleteAfterMinutes"}
	if len(got) != len(wantKeys) {
		t.Fatalf("chaves do lote = %v, quer exatamente %v", got, wantKeys)
	}
	for _, key := range wantKeys {
		if _, ok := got[key]; !ok {
			t.Fatalf("lote sem chave %q: %v", key, got)
		}
	}
	if got["id"] != resp.Data.BroadcastID || got["total"] != float64(4) ||
		got["enqueued"] != float64(3) || got["discarded"] != float64(1) ||
		got["pending"] != float64(3) || got["status"] != "running" ||
		got["finishedAt"] != nil || got["deleteAfterMinutes"] != float64(0) {
		t.Fatalf("lote listado errado: %v", got)
	}
}
