// Package metrics é um registry mínimo de métricas em formato texto
// Prometheus, sem dependência externa (Camada 7). Suporta counter,
// gauge e histograma de duração (buckets fixos + soma + count).
// Labels devem ser apenas agregados de baixa cardinalidade
// (método/rota/status/resultado) — nunca IDs de usuário ou canal.
package metrics

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Labels são pares chave/valor de uma série. A ordem não importa:
// o registry canonicaliza ordenando por chave.
type Labels map[string]string

type seriesKey struct {
	name   string
	labels string // forma canônica "k=v,k=v" já ordenada
}

type histogram struct {
	bounds  []float64
	buckets []uint64 // contagens por bucket (não cumulativas)
	sum     float64
	count   uint64
}

// Buckets padrão de duração em segundos (requests/chamadas curtas).
var defaultBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// JobBuckets cobre jobs que podem durar minutos (pipeline com lock,
// scheduler, backup): com o teto de 10s dos buckets padrão, tudo acima
// caía no +Inf e p95/p99 de job lento eram invisíveis.
var JobBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600, 1800}

type metricDef struct {
	help string
	typ  string // counter | gauge | histogram
}

// Registry é thread-safe.
type Registry struct {
	mu         sync.Mutex
	defs       map[string]metricDef
	counters   map[seriesKey]float64
	gauges     map[seriesKey]float64
	histograms map[seriesKey]*histogram
	labelsOf   map[seriesKey]Labels
}

func NewRegistry() *Registry {
	return &Registry{
		defs:       make(map[string]metricDef),
		counters:   make(map[seriesKey]float64),
		gauges:     make(map[seriesKey]float64),
		histograms: make(map[seriesKey]*histogram),
		labelsOf:   make(map[seriesKey]Labels),
	}
}

// Default é o registry global do processo.
var Default = NewRegistry()

func canonical(labels Labels) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+labels[k])
	}
	return strings.Join(parts, ",")
}

func (r *Registry) defineLocked(name, help, typ string) {
	if _, ok := r.defs[name]; !ok {
		r.defs[name] = metricDef{help: help, typ: typ}
	}
}

func (r *Registry) keyLocked(name string, labels Labels) seriesKey {
	k := seriesKey{name: name, labels: canonical(labels)}
	if _, ok := r.labelsOf[k]; !ok {
		cp := make(Labels, len(labels))
		for lk, lv := range labels {
			cp[lk] = lv
		}
		r.labelsOf[k] = cp
	}
	return k
}

// Inc incrementa um counter em 1.
func (r *Registry) Inc(name, help string, labels Labels) { r.Add(name, help, 1, labels) }

// Add soma delta a um counter.
func (r *Registry) Add(name, help string, delta float64, labels Labels) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defineLocked(name, help, "counter")
	r.counters[r.keyLocked(name, labels)] += delta
}

// SetGauge define o valor atual de um gauge.
func (r *Registry) SetGauge(name, help string, value float64, labels Labels) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defineLocked(name, help, "gauge")
	r.gauges[r.keyLocked(name, labels)] = value
}

// Observe registra uma duração em segundos num histograma (buckets padrão).
func (r *Registry) Observe(name, help string, seconds float64, labels Labels) {
	r.ObserveBuckets(name, help, seconds, labels, defaultBuckets)
}

// ObserveJob registra duração de job com JobBuckets (até 30min).
func (r *Registry) ObserveJob(name, help string, seconds float64, labels Labels) {
	r.ObserveBuckets(name, help, seconds, labels, JobBuckets)
}

// ObserveBuckets registra com bounds próprios. Os bounds da primeira
// observação de uma série valem para ela; não misture bounds na mesma
// métrica (séries diferentes podem ter bounds diferentes, mas o
// Prometheus espera o mesmo conjunto por métrica — use um conjunto só).
func (r *Registry) ObserveBuckets(name, help string, seconds float64, labels Labels, bounds []float64) {
	if len(bounds) == 0 {
		bounds = defaultBuckets
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defineLocked(name, help, "histogram")
	k := r.keyLocked(name, labels)
	h, ok := r.histograms[k]
	if !ok {
		h = &histogram{bounds: append([]float64(nil), bounds...), buckets: make([]uint64, len(bounds))}
		r.histograms[k] = h
	}
	for i, b := range h.bounds {
		if seconds <= b {
			h.buckets[i]++
			break
		}
	}
	h.sum += seconds
	h.count++
}

// DeleteGauge remove uma série de gauge. Usado quando o valor é
// desconhecido (ex.: erro de Redis no scrape): série ausente é
// honesta; 0 fingiria "fila vazia" com o Redis caído.
func (r *Registry) DeleteGauge(name string, labels Labels) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.gauges, seriesKey{name: name, labels: canonical(labels)})
}

// Value lê o valor atual de um counter (0 se a série não existe).
// Usado pelo vigia de alertas para o delta de falhas de broadcast
// na janela, sem depender de scrape do Prometheus.
func (r *Registry) Value(name string, labels Labels) float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counters[seriesKey{name: name, labels: canonical(labels)}]
}

// Atalhos no registry Default.
func Inc(name, help string, labels Labels) { Default.Inc(name, help, labels) }
func Add(name, help string, delta float64, labels Labels) {
	Default.Add(name, help, delta, labels)
}
func SetGauge(name, help string, value float64, labels Labels) {
	Default.SetGauge(name, help, value, labels)
}
func Observe(name, help string, seconds float64, labels Labels) {
	Default.Observe(name, help, seconds, labels)
}
func ObserveJob(name, help string, seconds float64, labels Labels) {
	Default.ObserveJob(name, help, seconds, labels)
}
func DeleteGauge(name string, labels Labels)   { Default.DeleteGauge(name, labels) }
func Value(name string, labels Labels) float64 { return Default.Value(name, labels) }

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func renderLabels(labels Labels, extraKey, extraVal string) string {
	keys := make([]string, 0, len(labels)+1)
	for k := range labels {
		keys = append(keys, k)
	}
	if extraKey != "" {
		keys = append(keys, extraKey)
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := labels[k]
		if k == extraKey {
			v = extraVal
		}
		parts = append(parts, fmt.Sprintf(`%s="%s"`, k, labelEscaper.Replace(v)))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Render devolve todas as séries em formato de exposição Prometheus,
// ordenadas por nome de métrica e labels para saída estável.
func (r *Registry) Render() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	names := make([]string, 0, len(r.defs))
	for n := range r.defs {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	for _, name := range names {
		def := r.defs[name]
		fmt.Fprintf(&b, "# HELP %s %s\n", name, strings.ReplaceAll(def.help, "\n", " "))
		fmt.Fprintf(&b, "# TYPE %s %s\n", name, def.typ)

		switch def.typ {
		case "counter":
			for _, k := range r.sortedKeysLocked(r.counters, name) {
				fmt.Fprintf(&b, "%s%s %s\n", name, renderLabels(r.labelsOf[k], "", ""), formatFloat(r.counters[k]))
			}
		case "gauge":
			for _, k := range r.sortedKeysLocked(r.gauges, name) {
				fmt.Fprintf(&b, "%s%s %s\n", name, renderLabels(r.labelsOf[k], "", ""), formatFloat(r.gauges[k]))
			}
		case "histogram":
			keys := make([]seriesKey, 0)
			for k := range r.histograms {
				if k.name == name {
					keys = append(keys, k)
				}
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i].labels < keys[j].labels })
			for _, k := range keys {
				h := r.histograms[k]
				var cumulative uint64
				for i, bound := range h.bounds {
					cumulative += h.buckets[i]
					fmt.Fprintf(&b, "%s_bucket%s %d\n", name,
						renderLabels(r.labelsOf[k], "le", formatFloat(bound)), cumulative)
				}
				fmt.Fprintf(&b, "%s_bucket%s %d\n", name,
					renderLabels(r.labelsOf[k], "le", "+Inf"), h.count)
				fmt.Fprintf(&b, "%s_sum%s %s\n", name, renderLabels(r.labelsOf[k], "", ""), formatFloat(h.sum))
				fmt.Fprintf(&b, "%s_count%s %d\n", name, renderLabels(r.labelsOf[k], "", ""), h.count)
			}
		}
	}
	return b.String()
}

func (r *Registry) sortedKeysLocked(m map[seriesKey]float64, name string) []seriesKey {
	keys := make([]seriesKey, 0)
	for k := range m {
		if k.name == name {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].labels < keys[j].labels })
	return keys
}
