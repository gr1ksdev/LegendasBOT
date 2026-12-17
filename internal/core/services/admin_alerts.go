package services

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// AlertSender é o subconjunto do bot para alertar o owner (fake em teste).
type AlertSender interface {
	SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error)
}

// AdminAlertWatcher vigia anomalias e avisa o privado do owner.
// Tick de 1min avaliando channel_events + filas; cada alerta passa
// pelo cooldown persistente (admin_alert_states) por tipo+canal,
// então restart/instância extra não viram spam. Resumo diário sai
// uma vez por dia no horário configurado (chave resumo:AAAA-MM-DD:HH:MM).
type AdminAlertWatcher struct {
	repo    *repositories.AdminPanelRepository
	panel   *AdminPanelService
	sender  AlertSender
	ownerID int64
	appURL  string
	nowFn   func() time.Time
	tick    time.Duration

	// Amostras do counter de falhas de envio de broadcast desta
	// instância (delta na última hora). Outra instância tem as
	// dela; o cooldown persistente dedupa o alerta entre elas.
	mu               sync.Mutex
	broadcastSamples []broadcastFailureSample
	// broadcastFailuresFn é injetável em teste.
	broadcastFailuresFn func() float64
}

type broadcastFailureSample struct {
	at    time.Time
	total float64
}

// minAlertCooldown é o piso do silêncio: config com 0 fazia cada
// instância alertar a cada tick (claim com notBefore=now sempre
// vencia). 5min mantém "sem silêncio" útil sem virar spam.
const minAlertCooldown = 5 * time.Minute

// alertLease é quanto a reserva do claim segura a chave enquanto
// o envio acontece (confirmação grava o cooldown de verdade).
const alertLease = 2 * time.Minute

func NewAdminAlertWatcher(repo *repositories.AdminPanelRepository, panel *AdminPanelService, sender AlertSender, ownerID int64, appURL string) *AdminAlertWatcher {
	return &AdminAlertWatcher{
		repo: repo, panel: panel, sender: sender,
		ownerID: ownerID, appURL: strings.TrimRight(appURL, "/"),
		nowFn: time.Now, tick: time.Minute,
	}
}

func (w *AdminAlertWatcher) Start(ctx context.Context) {
	if w == nil || w.sender == nil || w.ownerID == 0 {
		logger.WarnCtx(ctx, "ALERTS", "Vigia de alertas desativado (sem bot ou OWNER_ID)")
		return
	}
	logger.InfoCtx(ctx, "ALERTS", "Vigia de alertas do Painel Admin iniciado")
	// Primeira avaliação logo na subida (dead-letter/bot removido
	// durante o downtime não esperam o primeiro tick).
	w.EvaluateOnce(ctx, w.nowFn())
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.EvaluateOnce(ctx, w.nowFn())
		}
	}
}

// alert é um aviso candidato já formatado.
type alert struct {
	key       string // chave do cooldown (tipo:canal / tipo:global)
	text      string
	channelID int64 // 0 = sem botão "Abrir canal"
}

// EvaluateOnce roda uma rodada completa de avaliação em `now`
// (relógio injetável: testes chamam direto com fake sender).
func (w *AdminAlertWatcher) EvaluateOnce(ctx context.Context, now time.Time) {
	cfgModel, err := w.repo.GetAlertConfig(ctx)
	if err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Erro ao ler config de alertas: %v", err)
		return
	}
	cfg := alertConfigFromModel(cfgModel)
	cooldown := time.Duration(cfg.SilencioMinutos) * time.Minute
	if cooldown < minAlertCooldown {
		cooldown = minAlertCooldown
	}
	window := time.Duration(cfg.LimiarMinutos) * time.Minute

	var alerts []alert
	if cfg.EnabledErrosSeguidos {
		rows, err := w.repo.RecentChannelErrors(ctx, now.Add(-window), cfg.LimiarErros)
		if err != nil {
			logger.WarnCtx(ctx, "ALERTS", "Erros seguidos: %v", err)
		}
		for _, row := range rows {
			alerts = append(alerts, alert{
				key:       fmt.Sprintf("erros_seguidos:%d", row.ChannelID),
				channelID: row.ChannelID,
				text: fmt.Sprintf("⚠️ <b>Erros seguidos</b>\nCanal <b>%s</b> (%d) teve <b>%d erros</b> nos últimos %d min.\nÚltimo erro: <code>%s</code>",
					html.EscapeString(channelLabel(row.ChannelTitle, row.ChannelID)), row.ChannelID, row.Errors, cfg.LimiarMinutos, html.EscapeString(truncateRunes(row.LastError, 200))),
			})
		}
	}
	if cfg.EnabledBotRemovido {
		// Evento real do MyChatMember (últimas 24h; cooldown evita repetir).
		events, err := w.repo.RecentBotMembershipEvents(ctx, now.Add(-24*time.Hour))
		if err != nil {
			logger.WarnCtx(ctx, "ALERTS", "Bot removido: %v", err)
		}
		seen := map[int64]bool{}
		for _, ev := range events {
			if seen[ev.ChannelID] {
				continue
			}
			seen[ev.ChannelID] = true
			// Último evento do canal é a volta do bot: a remoção
			// antiga não re-alerta (e o fallback de permissão
			// também fica quieto para esse canal).
			if ev.EventType == "bot_restored" {
				continue
			}
			what := "foi removido do canal"
			if ev.EventType == "bot_lost_admin" {
				what = "perdeu o admin do canal"
			}
			alerts = append(alerts, alert{
				key:       fmt.Sprintf("bot_removido:%d", ev.ChannelID),
				channelID: ev.ChannelID,
				text: fmt.Sprintf("🚫 <b>Bot %s</b>\nCanal <b>%s</b> (%d). Os posts dele pararam de ser processados.",
					what, html.EscapeString(channelLabel(ev.ChannelTitle, ev.ChannelID)), ev.ChannelID),
			})
		}
		// Fallback: erro de permissão repetido sem evento de membership.
		rows, err := w.repo.PermissionErrorChannels(ctx, now.Add(-window), cfg.LimiarErros)
		if err != nil {
			logger.WarnCtx(ctx, "ALERTS", "Permissão repetida: %v", err)
		}
		for _, row := range rows {
			if seen[row.ChannelID] {
				continue
			}
			alerts = append(alerts, alert{
				key:       fmt.Sprintf("bot_removido:%d", row.ChannelID),
				channelID: row.ChannelID,
				text: fmt.Sprintf("🚫 <b>Bot sem permissão?</b>\nCanal <b>%s</b> (%d) teve <b>%d erros de permissão</b> nos últimos %d min — pode ter perdido o admin.",
					html.EscapeString(channelLabel(row.ChannelTitle, row.ChannelID)), row.ChannelID, row.Errors, cfg.LimiarMinutos),
			})
		}
	}
	if cfg.EnabledDeadLetter && w.panel != nil && w.panel.queues != nil {
		_, deadBroadcast, deadChannelPost, err := w.panel.queues(ctx)
		if err != nil {
			logger.WarnCtx(ctx, "ALERTS", "Dead-letters: %v", err)
		} else if deadBroadcast+deadChannelPost > 0 {
			alerts = append(alerts, alert{
				key: "dead_letter:global",
				text: fmt.Sprintf("☠️ <b>Dead-letter com jobs mortos</b>\nBroadcast: <b>%d</b> · Posts de canal: <b>%d</b>. Dá pra inspecionar e replayar no Monitoramento.",
					deadBroadcast, deadChannelPost),
			})
		}
	}
	if cfg.EnabledCanalParado {
		// Postava nos últimos 7 dias, mas nada há 48h.
		rows, err := w.repo.StaleChannels(ctx, now.Add(-7*24*time.Hour), now.Add(-48*time.Hour))
		if err != nil {
			logger.WarnCtx(ctx, "ALERTS", "Canal parado: %v", err)
		}
		for _, row := range rows {
			alerts = append(alerts, alert{
				key:       fmt.Sprintf("canal_parado:%d", row.ChannelID),
				channelID: row.ChannelID,
				text: fmt.Sprintf("😴 <b>Canal parado</b>\n<b>%s</b> (%d) não posta há mais de 48h (último post em %s).",
					html.EscapeString(channelLabel(row.ChannelTitle, row.ChannelID)), row.ChannelID,
					row.LastPostAt.In(adminPanelLocation()).Format("02/01 15:04")),
			})
		}
	}
	if cfg.EnabledBroadcastFalhas {
		deleteFailed := w.recentBroadcastFailures(ctx, now.Add(-time.Hour))
		sendFailed := w.recentBroadcastSendFailures(now)
		if deleteFailed+sendFailed >= int64(cfg.LimiarErros) {
			alerts = append(alerts, alert{
				key: "broadcast_falhas:global",
				text: fmt.Sprintf("📨 <b>Broadcast com muitas falhas</b>\nNa última hora: <b>%d envios falharam</b> e <b>%d exclusões automáticas falharam</b>. Veja o Monitoramento.",
					sendFailed, deleteFailed),
			})
		}
	}

	for _, a := range alerts {
		w.sendWithCooldown(ctx, a, now, cooldown)
	}
	w.maybeDailySummary(ctx, cfg, now)
}

// recentBroadcastFailures soma o "failed" dos eventos
// broadcast_auto_delete desde `since`.
func (w *AdminAlertWatcher) recentBroadcastFailures(ctx context.Context, since time.Time) int64 {
	events, err := w.repo.RecentBroadcastAutoDeleteEvents(ctx, since)
	if err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Falhas de broadcast: %v", err)
		return 0
	}
	var total int64
	for _, ev := range events {
		var md struct {
			Failed int64 `json:"failed"`
		}
		if json.Unmarshal([]byte(ev.Metadata), &md) == nil {
			total += md.Failed
		}
	}
	return total
}

// recentBroadcastSendFailures é o delta do counter
// broadcast_send_attempts_total{result="failed"} desta instância
// na última hora. A primeira amostra é a linha de base (falhas
// anteriores à subida não contam; dead-letter cobre o resto).
func (w *AdminAlertWatcher) recentBroadcastSendFailures(now time.Time) int64 {
	totalFn := w.broadcastFailuresFn
	if totalFn == nil {
		totalFn = func() float64 {
			return metrics.Value("broadcast_send_attempts_total", metrics.Labels{"result": "failed"})
		}
	}
	total := totalFn()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.broadcastSamples = append(w.broadcastSamples, broadcastFailureSample{at: now, total: total})
	cutoff := now.Add(-time.Hour)
	kept := w.broadcastSamples[:0]
	for _, sample := range w.broadcastSamples {
		if !sample.at.Before(cutoff) {
			kept = append(kept, sample)
		}
	}
	w.broadcastSamples = kept
	if len(kept) == 0 {
		return 0
	}
	delta := total - kept[0].total
	if delta < 0 {
		delta = 0
	}
	return int64(delta)
}

// maybeDailySummary envia o resumo de ontem uma vez por dia, no
// horário configurado (America/Sao_Paulo). A chave por data+horário
// é o dedup: restart depois do horário não reenvia, mas mudar o
// horário rearme o resumo daquele dia (novo horário, novo envio).
func (w *AdminAlertWatcher) maybeDailySummary(ctx context.Context, cfg AlertConfig, now time.Time) {
	if !cfg.ResumoDiario {
		return
	}
	loc := adminPanelLocation()
	local := now.In(loc)
	hourMin, err := time.Parse("15:04", cfg.ResumoHorario)
	if err != nil {
		return
	}
	scheduled := time.Date(local.Year(), local.Month(), local.Day(), hourMin.Hour(), hourMin.Minute(), 0, 0, loc)
	if local.Before(scheduled) {
		return
	}
	key := "resumo:" + local.Format("2006-01-02") + ":" + cfg.ResumoHorario
	notBefore := now.Add(-24 * time.Hour)
	claimed, leaseUntil, err := w.repo.ReserveAlert(ctx, key, now, notBefore, alertLease)
	if err != nil || !claimed {
		return
	}
	yesterday := time.Date(local.Year(), local.Month(), local.Day()-1, 0, 0, 0, 0, loc)
	agg, err := w.repo.DayAggregates(ctx, yesterday, yesterday.AddDate(0, 0, 1))
	if err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Resumo diário: %v", err)
		_ = w.repo.ReleaseAlert(ctx, key, leaseUntil, notBefore)
		return
	}
	newChannels, _ := w.repo.NewChannelsBetween(ctx, yesterday, yesterday.AddDate(0, 0, 1))
	text := fmt.Sprintf("📊 <b>Resumo de ontem</b> (%s)\nPosts: <b>%d</b> · Erros: <b>%d</b> · Canais ativos: <b>%d</b> · Canais novos: <b>%d</b>",
		yesterday.Format("02/01"), agg.Posts, agg.Errors, agg.ActiveChannels, newChannels)
	if err := w.send(ctx, alert{key: key, text: text}); err != nil {
		_ = w.repo.ReleaseAlert(ctx, key, leaseUntil, notBefore)
		return
	}
	_ = w.repo.ConfirmAlert(ctx, key, leaseUntil, now)
}

// sendWithCooldown reserva a chave com lease, envia e só então
// confirma o cooldown; falha de envio libera a chave para a
// próxima rodada (antes o claim consumia o silêncio e o alerta
// se perdia). Quem perde a reserva não envia.
func (w *AdminAlertWatcher) sendWithCooldown(ctx context.Context, a alert, now time.Time, cooldown time.Duration) {
	notBefore := now.Add(-cooldown)
	claimed, leaseUntil, err := w.repo.ReserveAlert(ctx, a.key, now, notBefore, alertLease)
	if err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Claim %s: %v", a.key, err)
		return
	}
	if !claimed {
		return
	}
	if err := w.send(ctx, a); err != nil {
		_ = w.repo.ReleaseAlert(ctx, a.key, leaseUntil, notBefore)
		return
	}
	_ = w.repo.ConfirmAlert(ctx, a.key, leaseUntil, now)
}

func (w *AdminAlertWatcher) send(ctx context.Context, a alert) error {
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: w.ownerID},
		Text:      a.text,
		ParseMode: telego.ModeHTML,
	}
	var row []telego.InlineKeyboardButton
	if w.appURL != "" {
		logsURL := w.appURL + "/admin/dash?tab=monitoramento"
		if a.channelID != 0 {
			logsURL += "&channelId=" + strconv.FormatInt(a.channelID, 10)
		}
		row = append(row, telego.InlineKeyboardButton{Text: "Ver logs", URL: logsURL})
	}
	if url := telegramChannelURL(a.channelID); url != "" {
		row = append(row, telego.InlineKeyboardButton{Text: "Abrir canal", URL: url})
	}
	if len(row) > 0 {
		params.ReplyMarkup = &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{row}}
	}
	sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := w.sender.SendMessage(sendCtx, params); err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Falha ao alertar owner (%s): %v", a.key, err)
		return err
	}
	return nil
}

// telegramChannelURL monta o link interno de canal/supergroup
// (-100xxxxxxxxxx → t.me/c/xxxxxxxxxx). Chat privado não tem link.
func telegramChannelURL(channelID int64) string {
	s := strconv.FormatInt(channelID, 10)
	if strings.HasPrefix(s, "-100") && len(s) > 4 {
		return "https://t.me/c/" + s[4:]
	}
	return ""
}

func channelLabel(title string, id int64) string {
	if strings.TrimSpace(title) != "" {
		return title
	}
	return strconv.FormatInt(id, 10)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
