package admincontroller

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Chave longa não trunca/colide: prefixo igual, sufixo diferente
// são pedidos diferentes; IDs de job/lote estáveis por chave.
func TestNoticeIdempotencyNoTruncationCollision(t *testing.T) {
	prefix := strings.Repeat("k", 200)
	a := noticeIdempotencyDigest(1, prefix+"-a")
	b := noticeIdempotencyDigest(1, prefix+"-b")
	if a == b {
		t.Fatal("chaves com mesmo prefixo colidiram (truncamento)")
	}
	if noticeJobID(1, "chave", 10) != noticeJobID(1, "chave", 10) {
		t.Fatal("job ID não é estável para a mesma chave+destinatário")
	}
	if noticeJobID(1, "chave", 10) == noticeJobID(1, "chave", 11) {
		t.Fatal("job ID igual para destinatários diferentes")
	}
	if noticeBroadcastID(1, "chave") != noticeBroadcastID(1, "chave") {
		t.Fatal("broadcast ID não é estável para a mesma chave")
	}
	if noticeJobID(1, "", 10) != "" {
		t.Fatal("sem chave, job ID deveria ser vazio (fila gera)")
	}
}

type fakeBatchRepo struct {
	setCalls  int
	failUntil int
}

func (f *fakeBatchRepo) CreateBroadcastBatch(ctx context.Context, batch *models.BroadcastBatch) error {
	return nil
}

func (f *fakeBatchRepo) GetBroadcastBatch(ctx context.Context, id string) (*models.BroadcastBatch, error) {
	return nil, nil
}

func (f *fakeBatchRepo) SetBroadcastBatchDispatch(ctx context.Context, id string, total, enqueued, dispatchDiscarded int) error {
	f.setCalls++
	if f.setCalls <= f.failUntil {
		return errors.New("db fora")
	}
	return nil
}

// Erro do SetDispatch é retentado e, persistindo, propagado —
// não ignorado com o lote preso em dispatching.
func TestSetBroadcastBatchDispatchRetry(t *testing.T) {
	repo := &fakeBatchRepo{failUntil: 2}
	c := &UsersAdminController{container: Deps{AdminPanelRepo: repo}}
	if err := c.setBroadcastBatchDispatch(context.Background(), "lote", 3, 3, 0); err != nil {
		t.Fatalf("deveria recuperar na retentativa: %v", err)
	}
	if repo.setCalls != 3 {
		t.Fatalf("chamadas = %d, quer 3", repo.setCalls)
	}
	repo2 := &fakeBatchRepo{failUntil: 99}
	c2 := &UsersAdminController{container: Deps{AdminPanelRepo: repo2}}
	if err := c2.setBroadcastBatchDispatch(context.Background(), "lote", 3, 3, 0); err == nil {
		t.Fatal("erro persistente deveria propagar")
	}
}
