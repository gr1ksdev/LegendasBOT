package channelpost

// StageQueueTelego enfileira o job de execução na fila durável
// (queue.go). O job é só dado; canal/permissões são recarregados e o
// pipeline de execução é remontado na instância que consumir.
func StageQueueTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		messageQueue.AddTelegoToQueue(pCtx)
		pCtx.StopPipeline = true
		return nil
	}
}
