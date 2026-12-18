package models

import "time"

// Tabelas do Painel Admin (migration 0012): broadcast com exclusão
// automática, alertas ao owner e registro do backup essencial.
// Fora da baseline congelada de propósito — quem cria é a migração
// SQL numerada, como manda internal/database/migrations.

// BroadcastBatch é um broadcast disparado (painel ou comando do
// Telegram), com ou sem exclusão automática (migration 0020: o
// lote sempre existe). Agrupa os jobs pelo broadcast_id e conta o
// desfecho final de cada destinatário: sent (entregue), failed
// (falha final/dead-letter), unreachable (erro permanente:
// bloqueado/desativado/chat inexistente) e discarded (descartado
// na validação). DispatchDiscarded conta quem nem entrou na fila
// (blacklist/inalcançável/desconhecido no dispatch); o discarded
// exposto na API soma os dois. AutoDeleteRecordedAt é o claim
// atômico do evento agregado de exclusão (só quem gravar primeiro
// registra, mesmo com 2+ instâncias); FinishedAt/status fecham o
// lote quando todos os jobs enfileirados têm desfecho final, com
// evento admin_audit/broadcast_finished registrado uma vez só
// (claim pelo UPDATE condicional do fechamento).
type BroadcastBatch struct {
	ID                 string `gorm:"type:text;primaryKey"`
	ActorID            int64  `gorm:"index"`
	Target             string
	DeleteAfterMinutes int
	// Total é quantos destinatários únicos o dispatch considerou
	// (enqueued + descartados no dispatch).
	Total int
	// Enqueued é quantos jobs entraram na fila; -1 enquanto o
	// dispatch ainda não terminou (o lote só fecha quando
	// sent+failed+unreachable+discarded == enqueued, enqueued >= 0;
	// o fechamento do auto-delete usa a mesma sentinela).
	Enqueued          int
	Sent              int
	Failed            int
	Unreachable       int
	Discarded         int
	DispatchDiscarded int
	// Status: dispatching (enqueued=-1) | running | finished.
	Status string `gorm:"type:text;default:'dispatching'"`
	// DispatchFingerprint é o hash canônico do payload que criou o
	// lote (migration 0021): retry com a mesma Idempotency-Key e
	// payload divergente é recusado (409) em vez de completar o
	// lote com outra mensagem. Vazio em lote legado/Telegram.
	DispatchFingerprint string `gorm:"type:text;default:''"`
	// OutcomesTracked: lote criado já com a tabela de desfechos
	// idempotentes (0021) — a reconciliação pode recomputar os
	// contadores a partir dela. Lote legado (false) nunca é
	// recomputado: os contadores dele vieram sem registro por job.
	OutcomesTracked bool `gorm:"default:false"`
	// AlertedFailures é a marca d'água do alerta de falhas finais:
	// quantas falhas (failed+unreachable) deste lote já entraram
	// num alerta enviado. Só o delta acima dela alerta de novo —
	// o mesmo lote não spamma a cada cooldown.
	AlertedFailures      int
	FinishedAt           *time.Time
	AutoDeleteRecordedAt *time.Time
	CreatedAt            time.Time `gorm:"autoCreateTime"`
	UpdatedAt            time.Time `gorm:"autoUpdateTime"`
}

// Completed é quantos jobs enfileirados já têm desfecho final.
func (b *BroadcastBatch) Completed() int {
	return b.Sent + b.Failed + b.Unreachable + b.Discarded
}

// Pending é quantos jobs enfileirados ainda não têm desfecho
// final (0 enquanto o dispatch não terminou ou já fechou — lote
// finished nunca expõe pending fantasma, mesmo legado com
// contadores zerados e enqueued histórico).
func (b *BroadcastBatch) Pending() int {
	if b.Enqueued < 0 || b.Status == "finished" || b.FinishedAt != nil {
		return 0
	}
	if p := b.Enqueued - b.Completed(); p > 0 {
		return p
	}
	return 0
}

// AdminAlertConfig é a configuração singleton (ID=1) dos alertas de
// anomalia enviados ao privado do owner. Defaults na migração:
// tudo ligado, limiar de 5 erros em 30min, silêncio de 6h por
// tipo+canal, resumo diário às 08:00.
type AdminAlertConfig struct {
	ID                     uint `gorm:"primaryKey"`
	EnabledErrosSeguidos   bool `gorm:"default:true"`
	EnabledBotRemovido     bool `gorm:"default:true"`
	EnabledDeadLetter      bool `gorm:"default:true"`
	EnabledCanalParado     bool `gorm:"default:true"`
	EnabledBroadcastFalhas bool `gorm:"default:true"`
	LimiarErros            int  `gorm:"default:5"`
	// LimiarBroadcastFalhas/Percentual são o limiar PRÓPRIO do
	// alerta de broadcast (migration 0020): falhas FINAIS
	// (failed+unreachable, sem tentativa e sem 429) na última hora
	// precisam atingir o absoluto E o percentual sobre os
	// concluídos para alertar.
	LimiarBroadcastFalhas     int       `gorm:"default:10"`
	LimiarBroadcastPercentual int       `gorm:"default:20"`
	LimiarMinutos             int       `gorm:"default:30"`
	SilencioMinutos           int       `gorm:"default:360"`
	ResumoDiario              bool      `gorm:"default:true"`
	ResumoHorario             string    `gorm:"type:text;default:'08:00'"`
	CreatedAt                 time.Time `gorm:"autoCreateTime"`
	UpdatedAt                 time.Time `gorm:"autoUpdateTime"`
}

// AdminAlertState é o dedup/cooldown persistente dos alertas:
// uma linha por chave (tipo:canal, tipo:global ou
// resumo:AAAA-MM-DD:HH:MM) com o último envio. Sobrevive a restart e
// vale entre instâncias (claim por UPDATE condicional).
type AdminAlertState struct {
	Key        string    `gorm:"type:text;primaryKey"`
	LastSentAt time.Time `gorm:"index"`
	// LeaseUntil é a reserva em andamento do claim em duas fases
	// (migration 0017): separado de LastSentAt para crash entre
	// reserva e envio não perder o alerta/resumo.
	LeaseUntil *time.Time
	CreatedAt  time.Time `gorm:"autoCreateTime"`
	UpdatedAt  time.Time `gorm:"autoUpdateTime"`
}

// AdminBackupRecord registra cada backup essencial gerado pelo
// painel (GET /api/admin/backup/status lê o mais recente). O
// pacote em si não fica no banco: vai para o R2 quando configurado
// ou volta como download na resposta do POST.
type AdminBackupRecord struct {
	ID        uint   `gorm:"primaryKey;autoIncrement"`
	Filename  string `gorm:"type:text"`
	SizeBytes int64
	CreatedAt time.Time `gorm:"autoCreateTime;index"`
}

// ChannelEventDailySummary é o agregado diário persistido de
// channel_events (migration 0015): a limpeza por retenção faz o
// rollup dos dias completos antes de apagar os eventos brutos,
// então o resumo de 90 dias do backup essencial não depende da
// retenção configurada dos logs (default 30 dias).
type ChannelEventDailySummary struct {
	Day            string `gorm:"type:text;primaryKey"`
	Posts          int64
	Errors         int64
	ActiveChannels int64
	CreatedAt      time.Time `gorm:"autoCreateTime"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime"`
}

// BroadcastJobOutcomeRecord é o claim idempotente do desfecho final
// de UM job (migration 0021): a PK é o job_id, então ack falho +
// reprocessamento (ou hook repetido) não conta o mesmo job duas
// vezes no lote. O insert e o incremento do contador do lote vão
// na mesma transação: ou os dois, ou nenhum (retry refaz).
type BroadcastJobOutcomeRecord struct {
	JobID       string `gorm:"type:text;primaryKey"`
	BroadcastID string `gorm:"type:text;index"`
	ChatID      int64
	Outcome     string    `gorm:"type:text"`
	CreatedAt   time.Time `gorm:"autoCreateTime;index"`
}
