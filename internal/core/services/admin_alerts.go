package services

import (
	"context"
	"fmt"
	"html"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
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
	// onSent roda após o envio confirmado (marca d'água do alerta
	// de broadcast); falha de envio não chama.
	onSent func(ctx context.Context)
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
	// Reconciliação de lotes de broadcast (contadores/fechamento/
	// abandonados) na mesma cadência do vigia.
	if w.panel != nil {
		w.panel.ReconcileBroadcastBatches(ctx)
	}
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
		snap, err := w.panel.queues(ctx)
		if err != nil || !snap.DeadKnown {
			logger.WarnCtx(ctx, "ALERTS", "Dead-letters indisponíveis (Redis fora): %v", err)
		} else if snap.DeadBroadcast+snap.DeadChannelPost > 0 {
			alerts = append(alerts, alert{
				key: "dead_letter:global",
				text: fmt.Sprintf("☠️ <b>Dead-letter com jobs mortos</b>\nBroadcast: <b>%d</b> · Posts de canal: <b>%d</b>. Dá pra inspecionar e replayar no Monitoramento.",
					snap.DeadBroadcast, snap.DeadChannelPost),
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
		if a, ok := w.broadcastFailureAlert(ctx, cfg, now); ok {
			alerts = append(alerts, a)
		}
	}

	for _, a := range alerts {
		w.sendWithCooldown(ctx, a, now, cooldown)
	}
	w.maybeDailySummary(ctx, cfg, now)
}

// minBroadcastAlertCompleted é a massa mínima de concluídos para
// alertar com lote ainda em andamento: sem ela, os primeiros jobs
// falhando disparam "100%" antes de o broadcast andar. Lote já
// concluído alerta mesmo pequeno (a conta é final).
const minBroadcastAlertCompleted = 10

// broadcastFailureAlert avalia as falhas FINAIS de broadcast
// (failed+unreachable; tentativa que ainda retenta não conta e
// 429/flood nunca vira desfecho final aqui):
//
//   - janela honesta: lotes concluídos na última hora + em
//     andamento criados nas últimas 24h (o texto diz isso);
//   - só o DELTA de falhas ainda não alertado (marca d'água por
//     lote) conta para o limiar absoluto — mesmo lote não spamma
//     a cada cooldown, falha nova acima do limiar re-alerta;
//   - percentual sobre concluídos + pendentes (denominador com a
//     fila): 10 falhas nos primeiros 10 de 1000 não são 100%;
//   - massa mínima de concluídos com lote em andamento e
//     percentual comparado sem truncamento (falhas*100 >=
//     limiar*denominador), exibido com uma casa decimal;
//   - falha de EXCLUSÃO automática é contada à parte (linha
//     failed com message_id), rotulada como exclusão — falha de
//     envio não entra nessa conta.
func (w *AdminAlertWatcher) broadcastFailureAlert(ctx context.Context, cfg AlertConfig, now time.Time) (alert, bool) {
	batches, err := w.repo.BroadcastBatchesForAlert(ctx, now.Add(-time.Hour), now.Add(-24*time.Hour))
	if err != nil {
		logger.WarnCtx(ctx, "ALERTS", "Falhas finais de broadcast: %v", err)
		return alert{}, false
	}
	var sent, failed, unreachable, discarded, pending, delta int
	allFinished := true
	var included []models.BroadcastBatch
	for _, b := range batches {
		if b.Enqueued < 0 {
			// Dispatch ainda aberto: denominador desconhecido —
			// este lote fica fora da conta até fechar (segundos),
			// sem suprimir o alerta dos demais.
			continue
		}
		included = append(included, b)
		sent += b.Sent
		failed += b.Failed
		unreachable += b.Unreachable
		discarded += b.Discarded
		pending += b.Pending()
		delta += b.Failed + b.Unreachable - b.AlertedFailures
		if b.Status != "finished" {
			allFinished = false
		}
	}
	finalFailures := failed + unreachable
	completed := sent + failed + unreachable + discarded
	denominator := completed + pending
	if denominator == 0 || delta < cfg.LimiarBroadcastFalhas {
		return alert{}, false
	}
	if !allFinished && completed < minBroadcastAlertCompleted {
		return alert{}, false
	}
	if finalFailures*100 < cfg.LimiarBroadcastPercentual*denominator {
		return alert{}, false
	}
	percent := float64(finalFailures) * 100 / float64(denominator)
	percentText := strings.Replace(fmt.Sprintf("%.1f", percent), ".", ",", 1)
	text := fmt.Sprintf("📨 <b>Broadcast com muitas falhas finais</b>\nLotes concluídos na última hora e em andamento (criados nas últimas 24h): <b>%d falhas finais</b> (%s%% de %d destinatários enfileirados; %d concluídos, %d pendentes) · enviados: <b>%d</b> · inalcançáveis: <b>%d</b> · descartados: <b>%d</b>.",
		finalFailures, percentText, denominator, completed, pending, sent, unreachable, discarded)
	if deleteFailed, derr := w.repo.RecentBroadcastDeleteFailures(ctx, now.Add(-time.Hour)); derr == nil && deleteFailed > 0 {
		text += fmt.Sprintf("\nExclusões automáticas que falharam na última hora: <b>%d</b>.", deleteFailed)
	}
	text += "\nVeja o Monitoramento."
	return alert{
		key:  "broadcast_falhas:global",
		text: text,
		onSent: func(ctx context.Context) {
			for _, b := range included {
				if err := w.repo.MarkBroadcastBatchAlerted(ctx, b.ID, b.Failed+b.Unreachable); err != nil {
					logger.WarnCtx(ctx, "ALERTS", "Marca d'água do alerta do lote %s: %v", b.ID, err)
				}
			}
		},
	}, true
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
	if a.onSent != nil {
		a.onSent(ctx)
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
	if btn, ok := w.logsButton(a.channelID); ok {
		row = append(row, btn)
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

// logsButton monta o botão "Ver logs" do alerta/resumo. HTTPS
// público vira web_app (abre a dashboard dentro do Telegram, já
// autenticado pelo InitData); HTTP público vira botão URL comum
// (fallback seguro: abre no navegador, sem web_app que o Telegram
// rejeitaria). Host local/privado/disfarçado, credencial ou query
// na APP_URL = sem botão — nunca URL que derrube o alerta inteiro.
// A URL é montada via url.URL (path/query escapados), não concat.
func (w *AdminAlertWatcher) logsButton(channelID int64) (telego.InlineKeyboardButton, bool) {
	if w.appURL == "" {
		return telego.InlineKeyboardButton{}, false
	}
	base, err := url.Parse(w.appURL)
	if err != nil || base.Host == "" || base.User != nil ||
		base.RawQuery != "" || base.Fragment != "" {
		return telego.InlineKeyboardButton{}, false
	}
	if base.Scheme != "https" && base.Scheme != "http" {
		return telego.InlineKeyboardButton{}, false
	}
	if !isPublicHost(base.Hostname()) {
		return telego.InlineKeyboardButton{}, false
	}
	if port := base.Port(); port != "" {
		if n, perr := strconv.Atoi(port); perr != nil || n < 1 || n > 65535 {
			return telego.InlineKeyboardButton{}, false
		}
	}
	rawQuery := "tab=monitoramento"
	if channelID != 0 {
		rawQuery += "&channelId=" + strconv.FormatInt(channelID, 10)
	}
	logsURL := (&url.URL{
		Scheme:   base.Scheme,
		Host:     base.Host,
		Path:     strings.TrimRight(base.Path, "/") + "/admin/dash",
		RawQuery: rawQuery,
	}).String()
	if base.Scheme == "https" {
		return telego.InlineKeyboardButton{
			Text:   "Ver logs",
			WebApp: &telego.WebAppInfo{URL: logsURL},
		}, true
	}
	return telego.InlineKeyboardButton{Text: "Ver logs", URL: logsURL}, true
}

// isPublicHost diz se o host é alcançável publicamente, barrando
// disfarces de endereço local: localhost. (ponto final),
// *.localhost, *.local, IP privado/loopback/link-local/
// unspecified/multicast, IPv4 em decimal/hex/octal ou forma curta
// (2130706433, 0x7f000001, 0177.0.0.1, 127.1) e hostname sem ponto
// (intranet) ou não-ASCII (IDN sem punycode).
func isPublicHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" || host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	for _, r := range host {
		if r > 127 {
			return false
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPublicIP(ip)
	}
	if ip, numeric := parseNumericIPv4(host); numeric {
		return ip != nil && isPublicIP(ip)
	}
	// Hostname: precisa de ponto (FQDN) e labels válidas; TLD
	// numérico é IP disfarçado malformado.
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	if _, err := strconv.Atoi(tld); err == nil {
		return false
	}
	return true
}

func isPublicIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() &&
		!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsMulticast()
}

// parseNumericIPv4 interpreta IPv4 em forma numérica não-canônica
// (inet_aton: decimal/hex 0x/octal 0, 1-4 partes). numeric=false
// se o host não é todo numérico; ip=nil se é numérico mas inválido.
func parseNumericIPv4(host string) (net.IP, bool) {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return nil, false
	}
	values := make([]uint64, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		var v uint64
		var err error
		switch {
		case strings.HasPrefix(part, "0x"):
			v, err = strconv.ParseUint(part[2:], 16, 64)
		case len(part) > 1 && part[0] == '0':
			v, err = strconv.ParseUint(part, 8, 64)
		default:
			v, err = strconv.ParseUint(part, 10, 64)
		}
		if err != nil {
			// Parte com letra: hostname comum, não IP numérico —
			// exceto hex sem 0x não existe em inet_aton.
			return nil, false
		}
		values = append(values, v)
	}
	// inet_aton: última parte ocupa os bytes restantes.
	var addr uint32
	for i, v := range values[:len(values)-1] {
		if v > 255 {
			return nil, true
		}
		addr |= uint32(v) << (24 - 8*i)
	}
	last := values[len(values)-1]
	remaining := 4 - (len(values) - 1)
	if last >= uint64(1)<<(8*remaining) {
		return nil, true
	}
	addr |= uint32(last)
	return net.IPv4(byte(addr>>24), byte(addr>>16), byte(addr>>8), byte(addr)), true
}

// isPublicHTTPSURL mantido para compatibilidade de teste/chamador:
// URL https com host público e sem credencial/query.
func isPublicHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	return isPublicHost(u.Hostname())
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
