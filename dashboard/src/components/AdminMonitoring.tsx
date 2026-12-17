import { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowUp,
  CheckCircle2,
  ChevronDown,
  Clock,
  Copy,
  Filter,
  Loader2,
  RefreshCw,
  Trash2,
  TriangleAlert,
  Wrench,
  XCircle,
} from "lucide-react";
import {
  clearDeadLetters,
  deleteAllAdminLogs,
  fetchAdminLogs,
  fetchDeadLetters,
  fetchMonitoringSummary,
  replayDeadLetters,
  type DeadLetterList,
  type DeadLetterQueue,
  type LogsFilters,
  type MonitoringSummary,
} from "../api/admin";
import type { Channel, ChannelEvent, User } from "../types.generated";
import { isAbortError } from "../api/client";
import { BottomSheet } from "./BottomSheet";
import { toast } from "./Toast";
import {
  AdminHead,
  AdmBadge,
  AdmEmpty,
  ConfirmSheet,
  CopyId,
  OwnerBadge,
  copyText,
  formatDateTime,
  userName,
  type ConfirmState,
} from "./adminShared";

/* Monitoramento do Painel Admin, fiel ao mock aprovado: métricas
 * tocáveis no topo (erros filtram os logs, dead-letters rolam até
 * a seção), barra compacta fixa sticky acompanhando a rolagem,
 * logs paginados com filtros em janela 80% (busca por texto/ID de
 * canal/ID de usuário no campo existente, origem incl. Ações
 * admin, status e datas), detalhe legível rótulo/valor com erro
 * traduzido e JSON só em Detalhes técnicos, dead-letters com
 * replay/limpar por fila e excluir todos só owner. */

const PAGE = 50;

const SOURCES: { id: string; label: string }[] = [
  { id: "", label: "Todas as origens" },
  { id: "channel_post", label: "Canal" },
  { id: "admin", label: "Ações admin" },
  { id: "schedule", label: "Agendamento" },
  { id: "system", label: "Sistema" },
];

function sourceLabel(source: string): string {
  const found = SOURCES.find((s) => s.id && source.startsWith(s.id));
  if (found) return found.label;
  if (source.includes("admin")) return "Ações admin";
  if (source.includes("schedul")) return "Agendamento";
  if (source.includes("broadcast")) return "Broadcast";
  if (source.includes("post_builder") || source.includes("postbuilder")) return "PostBuilder";
  if (source.includes("channel")) return "Canal";
  return source || "Sistema";
}

function eventTitle(event: ChannelEvent): string {
  const type = event.eventType || "";
  if (type.includes("error") || event.status === "error") return "Erro de envio";
  if (type.includes("broadcast")) return "Broadcast enviado";
  if (type.includes("blacklist")) return "Ação admin: blacklist";
  if (type.includes("admin")) return "Ação admin";
  if (type.includes("schedule")) return "Agendamento";
  if (type.includes("caption") || type.includes("template")) return "Legenda aplicada";
  if (type.includes("joined") || type.includes("start")) return "Novo cadastro";
  if (type.includes("post")) return "Post publicado";
  return type.replace(/_/g, " ") || "Evento";
}

/** Erro do Telegram traduzido para leitura; original fica no JSON. */
export function translateError(raw: string): string {
  const text = raw || "";
  const retry = text.match(/retry after (\d+)/i);
  if (/429|too many requests|flood/i.test(text)) {
    return `Limite do Telegram atingido (flood).${retry ? ` Dá para tentar de novo em ${retry[1]} segundos.` : ""}`;
  }
  if (/no permission to edit|not enough rights/i.test(text)) {
    return "O bot não tem permissão para editar mensagens neste canal. Confira se ele continua admin com permissão de edição.";
  }
  if (/kicked|bot was removed|chat member/i.test(text)) {
    return "O bot foi removido do canal, por isso não conseguiu editar o post.";
  }
  if (/chat not found/i.test(text)) {
    return "Canal não encontrado — ele pode ter sido apagado ou o bot perdeu o acesso.";
  }
  if (/blocked by the user|bot was blocked/i.test(text)) {
    return "O usuário bloqueou o bot, então a mensagem não chegou.";
  }
  if (/message to edit not found|message_id_invalid/i.test(text)) {
    return "A mensagem que seria editada não existe mais no canal.";
  }
  return "O Telegram recusou o envio. O retorno original está em Detalhes técnicos.";
}

interface FilterState {
  q: string;
  source: string;
  status: string;
  dateFrom: string;
  dateTo: string;
}

const EMPTY_FILTERS: FilterState = { q: "", source: "", status: "", dateFrom: "", dateTo: "" };

/** Busca: número negativo = ID de canal, número positivo = ID de
 * usuário, texto = busca livre (q) — campo único, como no mock. */
function filtersToQuery(filters: FilterState, offset: number): LogsFilters {
  const query: LogsFilters = { limit: PAGE, offset };
  const q = filters.q.trim();
  if (/^-\d+$/.test(q)) query.channelId = Number(q);
  else if (/^\d{5,}$/.test(q)) query.actorId = Number(q);
  else if (q) query.q = q;
  if (filters.source) query.source = filters.source;
  if (filters.status) query.status = filters.status;
  if (filters.dateFrom) query.dateFrom = filters.dateFrom;
  if (filters.dateTo) query.dateTo = filters.dateTo;
  return query;
}

export function AdminMonitoring({
  users,
  channels,
  isOwner,
  initialChannelId,
  onBack,
}: {
  users: User[];
  channels: Channel[];
  isOwner: boolean;
  initialChannelId?: number | null;
  onBack: () => void;
}) {
  const [summary, setSummary] = useState<MonitoringSummary | null>(null);
  const [summaryError, setSummaryError] = useState("");
  const [filters, setFilters] = useState<FilterState>(
    initialChannelId ? { ...EMPTY_FILTERS, q: String(initialChannelId) } : EMPTY_FILTERS,
  );
  const [events, setEvents] = useState<ChannelEvent[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [logsError, setLogsError] = useState("");
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [selected, setSelected] = useState<ChannelEvent | null>(null);
  const [dead, setDead] = useState<Record<DeadLetterQueue, DeadLetterList | null>>({
    broadcast: null,
    channelpost: null,
  });
  const [confirm, setConfirm] = useState<ConfirmState | null>(null);
  const [busyQueue, setBusyQueue] = useState<string>("");
  const logsAbortRef = useRef<AbortController | null>(null);
  const summaryAbortRef = useRef<AbortController | null>(null);
  const deadAbortRef = useRef<AbortController | null>(null);
  const deadRef = useRef<HTMLDivElement>(null);
  const topRef = useRef<HTMLDivElement>(null);
  const filtersRef = useRef(filters);
  filtersRef.current = filters;

  // Trocar filtro rápido: aborta a busca anterior; resposta velha
  // nunca sobrescreve a lista do filtro atual.
  const loadLogs = useCallback(async (next: FilterState, offset: number) => {
    logsAbortRef.current?.abort();
    const controller = new AbortController();
    logsAbortRef.current = controller;
    if (offset === 0) setLoading(true);
    else setLoadingMore(true);
    setLogsError("");
    try {
      const result = await fetchAdminLogs(filtersToQuery(next, offset), controller.signal);
      if (controller.signal.aborted) return;
      setTotal(result.total);
      setEvents((prev) => (offset === 0 ? result.events : [...prev, ...result.events]));
    } catch (err) {
      if (!isAbortError(err)) {
        setLogsError(err instanceof Error ? err.message : "Erro ao carregar os logs");
      }
    } finally {
      if (!controller.signal.aborted) {
        setLoading(false);
        setLoadingMore(false);
      }
    }
  }, []);

  const loadDead = useCallback(async () => {
    deadAbortRef.current?.abort();
    const controller = new AbortController();
    deadAbortRef.current = controller;
    const [broadcast, channelpost] = await Promise.all([
      fetchDeadLetters("broadcast", 50, controller.signal).catch(() => null),
      fetchDeadLetters("channelpost", 50, controller.signal).catch(() => null),
    ]);
    if (!controller.signal.aborted) setDead({ broadcast, channelpost });
  }, []);

  const loadSummary = useCallback(async () => {
    summaryAbortRef.current?.abort();
    const controller = new AbortController();
    summaryAbortRef.current = controller;
    try {
      setSummary(await fetchMonitoringSummary(controller.signal));
      setSummaryError("");
    } catch (err) {
      if (!isAbortError(err)) {
        setSummaryError(err instanceof Error ? err.message : "Erro ao carregar o monitoramento");
      }
    }
  }, []);

  useEffect(() => {
    void loadSummary();
    void loadDead();
    void loadLogs(filtersRef.current, 0);
    return () => {
      logsAbortRef.current?.abort();
      summaryAbortRef.current?.abort();
      deadAbortRef.current?.abort();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loadSummary, loadDead, loadLogs]);

  const applyFilters = (next: FilterState) => {
    setFilters(next);
    void loadLogs(next, 0);
  };

  const scrollToDead = () => deadRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  const scrollTop = () => topRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });

  const deadTotal = (dead.broadcast?.total ?? summary?.deadLettersBroadcast ?? 0) +
    (dead.channelpost?.total ?? summary?.deadLettersChannelPost ?? 0);
  const activeFilterCount =
    (filters.q.trim() ? 1 : 0) +
    (filters.source ? 1 : 0) +
    (filters.status ? 1 : 0) +
    (filters.dateFrom ? 1 : 0) +
    (filters.dateTo ? 1 : 0);

  const channelName = (id: number) => channels.find((c) => c.id === id)?.title || "";
  const personName = (id: number) => {
    const user = users.find((u) => u.id === id);
    return user ? userName(user) : "";
  };

  const replay = async (queue: DeadLetterQueue) => {
    setBusyQueue(`replay-${queue}`);
    try {
      const result = await replayDeadLetters(queue);
      toast.success(
        result.replayed === 1
          ? "Item reenviado para a fila."
          : `${result.replayed} itens reenviados para a fila.`,
      );
      await Promise.all([loadDead(), loadSummary()]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao reenviar os itens");
    } finally {
      setBusyQueue("");
    }
  };

  const clearQueue = (queue: DeadLetterQueue, label: string, count: number) => {
    setConfirm({
      title: `Limpar a fila ${label}?`,
      text: `${count} ${count === 1 ? "item será descartado" : "itens serão descartados"} sem reenvio. Isso não pode ser desfeito.`,
      confirmLabel: "Limpar fila",
      danger: true,
      onConfirm: async () => {
        try {
          await clearDeadLetters(queue);
          toast.success(`Fila ${label} limpa.`);
          await Promise.all([loadDead(), loadSummary()]);
        } catch (err) {
          toast.error(err instanceof Error ? err.message : "Erro ao limpar a fila");
        }
      },
    });
  };

  return (
    <section aria-label="Monitoramento" className="adm-sec">
      <div ref={topRef} className="adm-anchor" />
      <AdminHead
        title="Monitoramento"
        sub="Métricas, logs de canais e dead-letters num lugar só."
        onBack={onBack}
      />

      {summaryError && <p className="adm-error-box">{summaryError}</p>}

      <div className="adm-metrics">
        <button
          type="button"
          className={`adm-metric adm-metric-btn${filters.status === "success" ? " adm-metric-on" : ""}`}
          aria-label="Posts hoje. Toque para filtrar os sucessos."
          onClick={() => applyFilters({ ...filters, status: filters.status === "success" ? "" : "success" })}
        >
          <span className="adm-metric-icon" aria-hidden>
            <CheckCircle2 size={19} />
          </span>
          <span className="adm-metric-value" style={{ display: "block" }}>
            {(summary?.postsToday ?? 0).toLocaleString("pt-BR")}
          </span>
          <span className="adm-metric-label" style={{ display: "block" }}>Posts hoje</span>
          <span className="adm-metric-sub">Toque para ver os sucessos</span>
        </button>
        <button
          type="button"
          className={`adm-metric adm-metric-btn adm-metric-err${filters.status === "error" ? " adm-metric-on" : ""}`}
          aria-label="Erros hoje. Toque para filtrar os erros."
          onClick={() => applyFilters({ ...filters, status: filters.status === "error" ? "" : "error" })}
        >
          <span className="adm-metric-icon" aria-hidden>
            <XCircle size={19} />
          </span>
          <span className="adm-metric-value" style={{ display: "block" }}>
            {(summary?.errorsToday ?? 0).toLocaleString("pt-BR")}
          </span>
          <span className="adm-metric-label" style={{ display: "block" }}>Erros hoje</span>
          <span className="adm-metric-sub">Toque para filtrar os erros</span>
        </button>
        <button
          type="button"
          className="adm-metric adm-metric-btn"
          aria-label="Canais ativos hoje. Toque para filtrar."
          onClick={() => applyFilters({ ...EMPTY_FILTERS, dateFrom: new Date().toISOString().slice(0, 10) })}
        >
          <span className="adm-metric-icon" aria-hidden>
            <Activity size={19} />
          </span>
          <span className="adm-metric-value" style={{ display: "block" }}>
            {(summary?.activeChannelsToday ?? 0).toLocaleString("pt-BR")}
          </span>
          <span className="adm-metric-label" style={{ display: "block" }}>Canais ativos</span>
          <span className="adm-metric-sub">de {channels.length} conectados · toque para filtrar</span>
        </button>
        <button
          type="button"
          className="adm-metric adm-metric-btn"
          aria-label="Na fila agora. Toque para ver as dead-letters."
          onClick={scrollToDead}
        >
          <span className="adm-metric-icon" aria-hidden>
            <Clock size={19} />
          </span>
          <span className="adm-metric-value" style={{ display: "block" }}>
            {(summary?.queuePending ?? 0).toLocaleString("pt-BR")}
          </span>
          <span className="adm-metric-label" style={{ display: "block" }}>Na fila agora</span>
          <span className="adm-metric-sub">Aguardando envio · toque para ver as dead-letters</span>
        </button>
        <button
          type="button"
          className={`adm-metric adm-metric-btn adm-metric-wide${deadTotal > 0 ? " adm-metric-err" : ""}`}
          aria-label={`Dead-letters: ${deadTotal}. Toque para revisar.`}
          onClick={scrollToDead}
        >
          <span className="adm-metric-icon" aria-hidden>
            <Wrench size={19} />
          </span>
          <span className="adm-metric-wide-main">
            <span className="adm-metric-value" style={{ display: "block" }}>{deadTotal}</span>
            <span className="adm-metric-label" style={{ display: "block" }}>Dead-letters</span>
            <span className="adm-metric-sub">Envios que morreram na fila · toque para revisar</span>
          </span>
        </button>
      </div>

      <p className="adm-hint">
        Resumo do painel. As métricas vivas do Prometheus (/metrics) seguem intactas, sem passar por aqui.
      </p>

      {/* Barra compacta fixa: acompanha a rolagem dos logs. */}
      <div className="adm-mbar" role="group" aria-label="Métricas rápidas">
        <button
          type="button"
          className={`adm-mbar-btn${filters.status === "success" ? " adm-mbar-on" : ""}`}
          aria-pressed={filters.status === "success"}
          aria-label={`Posts hoje: ${summary?.postsToday ?? 0}. Toque para filtrar os sucessos.`}
          onClick={() => applyFilters({ ...filters, status: filters.status === "success" ? "" : "success" })}
        >
          <span className="adm-mbar-value">{(summary?.postsToday ?? 0).toLocaleString("pt-BR")}</span>
          <span className="adm-mbar-label">Posts hoje</span>
        </button>
        <button
          type="button"
          className={`adm-mbar-btn adm-mbar-err${filters.status === "error" ? " adm-mbar-on" : ""}`}
          aria-pressed={filters.status === "error"}
          aria-label={`Erros hoje: ${summary?.errorsToday ?? 0}. Toque para filtrar os erros.`}
          onClick={() => applyFilters({ ...filters, status: filters.status === "error" ? "" : "error" })}
        >
          <span className="adm-mbar-value">{(summary?.errorsToday ?? 0).toLocaleString("pt-BR")}</span>
          <span className="adm-mbar-label">Erros hoje</span>
        </button>
        <button
          type="button"
          className="adm-mbar-btn"
          aria-label={`Na fila agora: ${summary?.queuePending ?? 0}. Toque para ver as dead-letters.`}
          onClick={scrollToDead}
        >
          <span className="adm-mbar-value">{(summary?.queuePending ?? 0).toLocaleString("pt-BR")}</span>
          <span className="adm-mbar-label">Na fila</span>
        </button>
        <button
          type="button"
          className={`adm-mbar-btn${deadTotal > 0 ? " adm-mbar-err" : ""}`}
          aria-label={`Dead-letters: ${deadTotal}. Toque para revisar.`}
          onClick={scrollToDead}
        >
          <span className="adm-mbar-value">{deadTotal}</span>
          <span className="adm-mbar-label">Dead-letters</span>
        </button>
        <button type="button" className="adm-mbar-top" aria-label="Voltar às métricas" onClick={scrollTop}>
          <ArrowUp size={19} />
        </button>
      </div>

      <div className="adm-sec-head">
        <h3 className="adm-sec-title">Logs de canais</h3>
        <span className="adm-count">
          {total.toLocaleString("pt-BR")} {total === 1 ? "registro" : "registros"}
        </span>
      </div>

      <div className="adm-grid2">
        <button type="button" className="adm-btn-soft" onClick={() => setFiltersOpen(true)}>
          <Filter size={17} /> Filtros{activeFilterCount > 0 ? ` (${activeFilterCount})` : ""}
        </button>
        {isOwner ? (
          <button
            type="button"
            className="adm-btn-danger"
            disabled={total === 0}
            onClick={() =>
              setConfirm({
                title: "Excluir todos os logs?",
                text: `Os ${total.toLocaleString("pt-BR")} registros somem de vez, incluindo o histórico de ações admin.`,
                confirmLabel: "Excluir todos",
                danger: true,
                typeToConfirm: true,
                onConfirm: async () => {
                  try {
                    await deleteAllAdminLogs();
                    toast.success("Logs excluídos.");
                    await loadLogs(filters, 0);
                  } catch (err) {
                    toast.error(err instanceof Error ? err.message : "Erro ao excluir os logs");
                  }
                },
              })
            }
          >
            <Trash2 size={17} /> Excluir todos
          </button>
        ) : (
          <button type="button" className="adm-btn-danger adm-disabled" disabled aria-label="Excluir todos os logs (só owner)">
            <Trash2 size={17} /> Excluir todos <OwnerBadge />
          </button>
        )}
      </div>

      {logsError && <p className="adm-error-box">{logsError}</p>}

      {loading ? (
        <div className="adm-empty">
          <Loader2 size={26} className="adm-spin" style={{ margin: "0 auto" }} aria-hidden />
          <p className="adm-empty-text">Carregando logs…</p>
        </div>
      ) : events.length === 0 ? (
        <AdmEmpty
          title="Nenhum log aqui"
          text={
            activeFilterCount > 0
              ? "Nenhum registro bate com os filtros atuais."
              : "Os registros foram excluídos. Novos eventos aparecem aqui."
          }
        />
      ) : (
        <div className="adm-card">
          <div className="adm-divide">
            {events.map((event) => {
              const isError = event.status === "error";
              const title = eventTitle(event);
              const where = event.channelTitle || channelName(event.channelId) || personName(event.actorId);
              return (
                <button
                  key={event.id}
                  type="button"
                  className="adm-row"
                  aria-label={`Detalhes: ${title}`}
                  onClick={() => setSelected(event)}
                >
                  <span
                    aria-hidden
                    className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full"
                    style={{
                      background: isError ? "var(--error-bg)" : "var(--surface-soft)",
                      color: isError ? "var(--error-text)" : "var(--accent)",
                    }}
                  >
                    {isError ? <TriangleAlert size={18} /> : <CheckCircle2 size={18} />}
                  </span>
                  <span className="adm-row-main">
                    <span className="adm-row-title">{title}</span>
                    <span className="adm-row-sub">
                      {where ? `${where} · ` : ""}
                      {formatDateTime(event.created_at)}
                    </span>
                    {isError && event.errorMessage && (
                      <span className="adm-row-sub" style={{ color: "var(--error-text)" }}>
                        {translateError(event.errorMessage)}
                      </span>
                    )}
                  </span>
                  <AdmBadge kind={isError ? "err" : "ok"}>{isError ? "Erro" : "Sucesso"}</AdmBadge>
                </button>
              );
            })}
          </div>
          <p className="adm-hint" style={{ textAlign: "center", marginTop: 14 }}>
            Mostrando {events.length.toLocaleString("pt-BR")} de {total.toLocaleString("pt-BR")}
          </p>
          {events.length < total ? (
            <button
              type="button"
              className="adm-btn-soft"
              style={{ marginTop: 10 }}
              disabled={loadingMore}
              onClick={() => void loadLogs(filters, events.length)}
            >
              {loadingMore ? "Carregando…" : `Carregar mais logs (restam ${(total - events.length).toLocaleString("pt-BR")})`}
            </button>
          ) : (
            <p className="adm-hint" style={{ textAlign: "center" }}>Fim dos registros.</p>
          )}
        </div>
      )}

      <div ref={deadRef} className="adm-anchor" />
      <div className="adm-sec-head">
        <h3 className="adm-sec-title">Dead-letters</h3>
        <span className="adm-count">{deadTotal} {deadTotal === 1 ? "item parado" : "itens parados"}</span>
      </div>
      <p className="adm-hint" style={{ marginTop: 0 }}>
        Envios que falharam e saíram da fila. Replay devolve o item para a fila; limpar descarta sem reenvio.
      </p>

      {(["broadcast", "channelpost"] as DeadLetterQueue[]).map((queue) => {
        const list = dead[queue];
        const label = queue === "broadcast" ? "Broadcast" : "Posts de canal (channelpost)";
        const count = list?.total ?? 0;
        return (
          <div key={queue} className="adm-card">
            <div className="adm-row">
              <span className="adm-row-main">
                <span className="adm-row-title">{label}</span>
                <span className="adm-row-sub">
                  {count === 0 ? "Nenhum item parado" : `${count} ${count === 1 ? "item" : "itens"}`}
                </span>
              </span>
              <span className="adm-count">{count}</span>
            </div>
            {list && list.items.length > 0 && (
              <div className="adm-divide" style={{ marginTop: 12 }}>
                {list.items.slice(0, 10).map((item, i) => (
                  <DeadItem key={i} item={item} channelName={channelName} personName={personName} />
                ))}
              </div>
            )}
            {count > 0 && (
              <div className="adm-grid2" style={{ marginTop: 14 }}>
                <button
                  type="button"
                  className="adm-btn"
                  disabled={busyQueue === `replay-${queue}`}
                  aria-label={`Replay de ${label}`}
                  onClick={() => void replay(queue)}
                >
                  <RefreshCw size={17} className={busyQueue === `replay-${queue}` ? "adm-spin" : ""} /> Replay
                </button>
                <button
                  type="button"
                  className="adm-btn-danger"
                  aria-label={`Limpar a fila ${label}`}
                  onClick={() => clearQueue(queue, label, count)}
                >
                  <Trash2 size={17} /> Limpar fila
                </button>
              </div>
            )}
          </div>
        );
      })}

      {filtersOpen && (
        <FiltersSheet
          initial={filters}
          channels={channels}
          onClose={() => setFiltersOpen(false)}
          onApply={(next) => {
            setFiltersOpen(false);
            applyFilters(next);
          }}
        />
      )}
      {selected && (
        <LogDetailSheet
          event={selected}
          channelName={channelName}
          personName={personName}
          onClose={() => setSelected(null)}
        />
      )}
      {confirm && <ConfirmSheet state={confirm} onClose={() => setConfirm(null)} />}
    </section>
  );
}

function DeadItem({
  item,
  channelName,
  personName,
}: {
  item: unknown;
  channelName: (id: number) => string;
  personName: (id: number) => string;
}) {
  const record = (item && typeof item === "object" ? item : {}) as Record<string, unknown>;
  const chatId = Number(record.chat_id ?? record.chatId ?? 0);
  const update = record.update as { channel_post?: { chat?: { id?: number; title?: string } } } | undefined;
  const channelId = update?.channel_post?.chat?.id ?? (chatId < 0 ? chatId : 0);
  const text = typeof record.text === "string" ? record.text : "";
  const attempts = Number(record.attempts ?? 0);
  const enqueuedAt = typeof record.enqueued_at === "string" ? record.enqueued_at : "";
  const where =
    update?.channel_post?.chat?.title ||
    (channelId ? channelName(channelId) : "") ||
    (chatId > 0 ? personName(chatId) : "");
  const title = where || (chatId ? `Destino ${chatId}` : "Item da fila");
  return (
    <div className="adm-row">
      <span
        aria-hidden
        className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full"
        style={{ background: "var(--error-bg)", color: "var(--error-text)" }}
      >
        <Wrench size={18} />
      </span>
      <span className="adm-row-main">
        <span className="adm-row-title">{title}</span>
        <span className="adm-row-sub">
          {text ? `${text.slice(0, 80)} · ` : ""}
          {attempts > 0 ? `${attempts} tentativas` : "tentativas esgotadas"}
          {enqueuedAt ? ` · ${formatDateTime(enqueuedAt)}` : ""}
        </span>
      </span>
      {chatId !== 0 && <CopyId id={chatId} label={title} />}
    </div>
  );
}

function FiltersSheet({
  initial,
  channels,
  onClose,
  onApply,
}: {
  initial: FilterState;
  channels: Channel[];
  onClose: () => void;
  onApply: (filters: FilterState) => void;
}) {
  const [draft, setDraft] = useState(initial);
  return (
    <BottomSheet
      ariaLabel="Filtrar logs"
      title="Filtrar logs"
      subtitle="Combine os filtros para achar um registro."
      onClose={onClose}
      footer={
        <div className="adm-grid2">
          <button type="button" className="adm-btn-soft" onClick={() => setDraft(EMPTY_FILTERS)}>
            Limpar
          </button>
          <button type="button" className="adm-btn" onClick={() => onApply(draft)}>
            Aplicar filtros
          </button>
        </div>
      }
    >
      <div className="adm-field">
        <p className="adm-label">Busca</p>
        <input
          className="adm-input"
          value={draft.q}
          onChange={(e) => setDraft({ ...draft, q: e.target.value })}
          placeholder="Texto, ID do canal ou usuário"
          aria-label="Buscar por texto, ID do canal ou do usuário"
          autoComplete="off"
        />
        <p className="adm-hint">ID negativo filtra o canal; ID positivo, o usuário.</p>
      </div>
      <div className="adm-field">
        <p className="adm-label">Canal</p>
        <select
          className="adm-select"
          aria-label="Todos os canais"
          value={/^-\d+$/.test(draft.q.trim()) ? draft.q.trim() : ""}
          onChange={(e) => setDraft({ ...draft, q: e.target.value })}
        >
          <option value="">Todos os canais</option>
          {channels.map((channel) => (
            <option key={channel.id} value={channel.id}>
              {channel.title || channel.id}
            </option>
          ))}
        </select>
      </div>
      <div className="adm-field">
        <p className="adm-label">Origem</p>
        <select
          className="adm-select"
          aria-label="Origem"
          value={draft.source}
          onChange={(e) => setDraft({ ...draft, source: e.target.value })}
        >
          {SOURCES.map((source) => (
            <option key={source.id || "todas"} value={source.id}>
              {source.label}
            </option>
          ))}
        </select>
      </div>
      <div className="adm-field">
        <p className="adm-label">Status</p>
        <select
          className="adm-select"
          aria-label="Status"
          value={draft.status}
          onChange={(e) => setDraft({ ...draft, status: e.target.value })}
        >
          <option value="">Todos</option>
          <option value="success">Sucesso</option>
          <option value="error">Erro</option>
          <option value="info">Info</option>
          <option value="skipped">Ignorado</option>
        </select>
      </div>
      <div className="adm-grid2">
        <div>
          <p className="adm-label">De</p>
          <input
            className="adm-input"
            type="date"
            value={draft.dateFrom}
            onChange={(e) => setDraft({ ...draft, dateFrom: e.target.value })}
            aria-label="Data inicial"
          />
        </div>
        <div>
          <p className="adm-label">Até</p>
          <input
            className="adm-input"
            type="date"
            value={draft.dateTo}
            onChange={(e) => setDraft({ ...draft, dateTo: e.target.value })}
            aria-label="Data final"
          />
        </div>
      </div>
    </BottomSheet>
  );
}

function LogDetailSheet({
  event,
  channelName,
  personName,
  onClose,
}: {
  event: ChannelEvent;
  channelName: (id: number) => string;
  personName: (id: number) => string;
  onClose: () => void;
}) {
  const [techOpen, setTechOpen] = useState(false);
  let metadata: Record<string, unknown> = {};
  try {
    metadata = event.metadata ? (JSON.parse(event.metadata) as Record<string, unknown>) : {};
  } catch {
    metadata = {};
  }
  const rows: [string, string][] = [
    ["Quando", formatDateTime(event.created_at)],
    ["Origem", sourceLabel(event.source)],
    ["Status", event.status === "error" ? "Erro" : event.status === "success" ? "Sucesso" : event.status],
  ];
  const channelTitle = event.channelTitle || channelName(event.channelId);
  if (channelTitle || event.channelId) rows.push(["Canal", channelTitle || String(event.channelId)]);
  if (event.channelId) rows.push(["ID do canal", String(event.channelId)]);
  if (event.ownerId) rows.push(["Dono do canal", personName(event.ownerId) || String(event.ownerId)]);
  if (event.actorId) rows.push(["Ator", personName(event.actorId) || String(event.actorId)]);
  if (event.messageType) rows.push(["Tipo de mensagem", event.messageType]);
  if (typeof metadata.caption === "string") rows.push(["Legenda", metadata.caption]);
  if (typeof metadata.template === "string") rows.push(["Template", metadata.template]);
  if (typeof metadata.action === "string") rows.push(["Ação", metadata.action]);
  if (typeof metadata.targetUserId === "number") {
    rows.push(["Usuário alvo", personName(metadata.targetUserId) || String(metadata.targetUserId)]);
  }
  if (typeof metadata.durationMs === "number") rows.push(["Duração", `${metadata.durationMs} ms`]);
  if (typeof metadata.summary === "string") rows.push(["Resumo", metadata.summary]);

  return (
    <BottomSheet ariaLabel="Detalhes do evento" title={eventTitle(event)} onClose={onClose}>
      <div className="adm-stack">
        {event.status === "error" && event.errorMessage && (
          <p className="adm-error-box">{translateError(event.errorMessage)}</p>
        )}
        <div className="adm-kv-box">
          {rows.map(([label, value]) => (
            <div key={label} className="adm-kv">
              <span className="adm-kv-k">{label}</span>
              <span className="adm-kv-v">{value}</span>
            </div>
          ))}
        </div>
        <button
          type="button"
          className="adm-tech-btn"
          aria-expanded={techOpen}
          onClick={() => setTechOpen((v) => !v)}
        >
          Detalhes técnicos
          <span className="adm-chev" aria-hidden>
            <ChevronDown size={18} style={{ transform: techOpen ? "rotate(180deg)" : undefined }} />
          </span>
        </button>
        {techOpen && (
          <>
            <pre className="adm-mono">{JSON.stringify(event, null, 2)}</pre>
            <button
              type="button"
              className="adm-btn-soft"
              onClick={() => void copyText(JSON.stringify(event, null, 2), "JSON copiado")}
            >
              <Copy size={17} /> Copiar JSON
            </button>
          </>
        )}
      </div>
    </BottomSheet>
  );
}
