package models

import "time"

// Tabelas do Painel Admin (migration 0012): broadcast com exclusão
// automática, alertas ao owner e registro do backup essencial.
// Fora da baseline congelada de propósito — quem cria é a migração
// SQL numerada, como manda internal/database/migrations.

// BroadcastBatch é um broadcast disparado pelo painel com
// deleteAfterMinutes > 0. Agrupa os auto_delete_posts gerados por
// cada envio (broadcast_id) para, quando o último vencer, registrar
// UM evento admin_audit/broadcast_auto_delete com sucesso/falhas.
// AutoDeleteRecordedAt é o claim atômico desse registro (só quem
// gravar primeiro registra, mesmo com 2+ instâncias).
type BroadcastBatch struct {
	ID                 string `gorm:"type:text;primaryKey"`
	ActorID            int64  `gorm:"index"`
	Target             string
	DeleteAfterMinutes int
	// Enqueued é quantos jobs entraram na fila; -1 enquanto o
	// dispatch ainda não terminou (o lote só fecha quando
	// deleted+failed == enqueued com enqueued >= 0).
	Enqueued             int
	AutoDeleteRecordedAt *time.Time
	CreatedAt            time.Time `gorm:"autoCreateTime"`
	UpdatedAt            time.Time `gorm:"autoUpdateTime"`
}

// AdminAlertConfig é a configuração singleton (ID=1) dos alertas de
// anomalia enviados ao privado do owner. Defaults na migração:
// tudo ligado, limiar de 5 erros em 30min, silêncio de 6h por
// tipo+canal, resumo diário às 08:00.
type AdminAlertConfig struct {
	ID                     uint      `gorm:"primaryKey"`
	EnabledErrosSeguidos   bool      `gorm:"default:true"`
	EnabledBotRemovido     bool      `gorm:"default:true"`
	EnabledDeadLetter      bool      `gorm:"default:true"`
	EnabledCanalParado     bool      `gorm:"default:true"`
	EnabledBroadcastFalhas bool      `gorm:"default:true"`
	LimiarErros            int       `gorm:"default:5"`
	LimiarMinutos          int       `gorm:"default:30"`
	SilencioMinutos        int       `gorm:"default:360"`
	ResumoDiario           bool      `gorm:"default:true"`
	ResumoHorario          string    `gorm:"type:text;default:'08:00'"`
	CreatedAt              time.Time `gorm:"autoCreateTime"`
	UpdatedAt              time.Time `gorm:"autoUpdateTime"`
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
