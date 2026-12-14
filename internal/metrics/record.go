package metrics

import (
	"runtime"
	"strconv"
	"time"

	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
)

// Helpers de registro das métricas do Pacote 3 (observabilidade).
// Todas as labels são de lista fechada/baixa cardinalidade — nunca ID
// de usuário/canal/chat, nunca mensagem de erro crua.

// RecordTelegramError classifica e conta um erro da Bot API.
// source é o caminho chamador de lista fechada (executor, broadcast,
// scheduler, autodelete, api_caller...). err nil não conta.
func RecordTelegramError(source string, err error) {
	if err == nil {
		return
	}
	class := tgerr.Classify(err)
	Inc("telegram_api_errors_total",
		"Erros da Bot API do Telegram por fonte, classe (429/403/400/other/network) e bloqueio permanente.",
		Labels{"source": source, "class": class.Label, "blocked": strconv.FormatBool(class.Blocked)})
}

// RecordAuthFailure conta falha de autenticação/autorização por fluxo
// e motivo (listas fechadas nos chamadores).
func RecordAuthFailure(flow, reason string) {
	Inc("auth_failures_total", "Falhas de autenticacao/autorizacao por fluxo e motivo.",
		Labels{"flow": flow, "reason": reason})
}

// RecordPost conta post processado por fonte de negócio.
func RecordPost(source, result string) {
	Inc("posts_total", "Posts processados por fonte (channel_post/post_builder/scheduler/broadcast) e resultado.",
		Labels{"source": source, "result": result})
}

// RecordCache conta hit/miss/erro de cache por cache e camada (l1/l2).
func RecordCache(cache, layer, result string) {
	Inc("cache_requests_total", "Consultas de cache por cache, camada (l1/l2) e resultado (hit/miss/error).",
		Labels{"cache": cache, "layer": layer, "result": result})
}

// Heartbeat marca o instante da última iteração de um loop de fundo
// (scheduler/autodelete). O alerta é sobre a IDADE no scrape:
// time() - <metric> grande = loop parado, mesmo sem item vencido.
func Heartbeat(loop string) {
	SetGauge("background_loop_last_iteration_timestamp_seconds",
		"Timestamp Unix da ultima iteracao de cada loop de fundo (scheduler/autodelete).",
		float64(time.Now().Unix()), Labels{"loop": loop})
}

var processStart = time.Now()

// CollectProcess atualiza os gauges de processo (goroutines, memória,
// GC) lidos no scrape — sem goroutine coletora própria.
func CollectProcess() {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	SetGauge("process_goroutines", "Goroutines vivas.", float64(runtime.NumGoroutine()), nil)
	SetGauge("process_resident_memory_bytes", "Memoria obtida do SO (MemStats.Sys).", float64(ms.Sys), nil)
	SetGauge("go_heap_alloc_bytes", "Heap em uso (MemStats.HeapAlloc).", float64(ms.HeapAlloc), nil)
	SetGauge("go_heap_sys_bytes", "Heap obtido do SO (MemStats.HeapSys).", float64(ms.HeapSys), nil)
	SetGauge("go_gc_cycles_total", "Ciclos de GC completados (gauge espelhando MemStats.NumGC).", float64(ms.NumGC), nil)
	SetGauge("go_gc_pause_seconds_total", "Pausa acumulada de GC em segundos (MemStats.PauseTotalNs).",
		float64(ms.PauseTotalNs)/1e9, nil)
	SetGauge("go_next_gc_bytes", "Meta de heap do proximo GC (MemStats.NextGC).", float64(ms.NextGC), nil)
	SetGauge("process_start_time_seconds", "Timestamp Unix de inicio do processo.",
		float64(processStart.Unix()), nil)
	SetGauge("process_uptime_seconds", "Segundos desde o inicio do processo.",
		time.Since(processStart).Seconds(), nil)
}
