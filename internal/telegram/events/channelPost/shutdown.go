package channelpost

import (
	"context"
	"time"
)

// WaitIdle espera os jobs já despachados para as lanes terminarem
// (shutdown A14): o main chama antes de fechar Redis/DB para o job
// em andamento não perder as dependências no meio da edição.
// Jobs ainda na fila Redis não são tocados — ficam para o próximo
// boot (claim expirado/at-least-once). Retorna false no timeout.
func WaitIdle(ctx context.Context, timeout time.Duration) bool {
	// Para o dispatcher antes de drenar: sem isto job novo
	// continuava saindo da fila Redis para as lanes durante o
	// shutdown e o "idle" nunca era estável.
	messageQueue.StopDispatch()
	deadline := time.Now().Add(timeout)
	for {
		if messageQueue.activeLaneJobs() == 0 && messageQueue.pendingRequeues() == 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			// ctx aqui é o prazo do shutdown, não o do processo:
			// segue até o deadline local.
			time.Sleep(50 * time.Millisecond)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// activeLaneJobs soma os refs das lanes (jobs despachados ainda
// não concluídos).
func (q *MessageQueue) activeLaneJobs() int {
	q.lanesMu.Lock()
	defer q.lanesMu.Unlock()
	total := 0
	for _, lane := range q.lanes {
		total += lane.refs
	}
	return total
}

// pendingRequeues conta requeueAsync em andamento.
func (q *MessageQueue) pendingRequeues() int {
	return int(q.requeueActive.Load())
}
