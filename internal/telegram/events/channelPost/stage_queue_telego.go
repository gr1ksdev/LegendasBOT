package channelpost

import (
	"context"
)

func StageQueueTelego(c Deps, executionPipeline *PipelineTelego) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		workerCtx := *pCtx
		// O job roda no worker depois que o handler retorna (e o ctx do
		// update e cancelado): desacopla do cancelamento; o prazo e
		// aplicado em PipelineJobTelego.Run.
		workerCtx.Ctx = context.WithoutCancel(pCtx.Ctx)
		workerCtx.StopPipeline = false

		messageQueue.AddTelegoToQueue(&workerCtx, executionPipeline)

		pCtx.StopPipeline = true
		return nil
	}
}
