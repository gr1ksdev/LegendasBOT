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
  Megaphone,
  RefreshCw,
  Trash2,
  TriangleAlert,
  Wrench,
  XCircle,
} from "lucide-react";
import {
  clearDeadLetters,
  deleteAllAdminLogs,
  fetchAdminBroadcasts,
  fetchAdminLogs,
  fetchDeadLetters,
  fetchMonitoringSummary,
  replayDeadLetters,
  type BroadcastBatch,
  type DeadLetterList,
  type DeadLetterQueue,
  type LogsFilters,
  type MonitoringSummary,
} from "../api/admin";
import { useSilentPolling } from "../lib/useSilentPolling";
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
 * replay/limpar por fila e excluir todos só owner. Polling
 * silencioso de ~12s (pausa com aba oculta e sheet/diálogo
 * aberto): atualiza métricas, broadcasts, logs e dead-letters
 * sem piscar a lista, sem perder paginação/scroll e sem virar
 * "0 itens" em erro de leitura — mantém os dados e sinaliza
 * discreto. */

const PAGE = 50;
const POLL_MS = 12_000;
/** Teto de logs renderizados: o polling relê a janela já aberta
 * (sem crescer a lista a cada ciclo) e o "carregar mais" para
 * aqui — acima disso, filtro é o caminho. */
const MAX_RENDERED_LOGS = 300;
/** Backend limita cada leitura de logs a 100. */
const LOGS_FETCH_CHUNK = 100;
/** Dead-letters exibidas por fila; o polling busca só isso (a
 * contagem vem no `total` da resposta, sem perder o número). */
const DEAD_RENDERED = 10;
/** Lote ativo velho demais é travado, não "Enviando" eterno:
 * dispatch é só enfileirar (minutos); o envio roda a ~30/s com
 * retry de flood limitado, então horas já é anomalia. O lote
 * vai para o histórico como Travado; se um dia fechar, o
 * polling mostra o desfecho real. */
const BROADCAST_DISPATCH_STUCK_MS = 60 * 60_000;
const BROADCAST_RUNNING_STUCK_MS = 6 * 60 * 60_000;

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
  if (type.includes("broadcast")) {
    // Exclusão automática agregada do lote: não é enfileiramento.
    if (type.includes("auto_delete") || type.includes("auto-delete")) {
      return "Exclusão automática do broadcast";
    }
    try {
      const meta = JSON.parse(event.metadata || "{}") as { title?: string };
      if (meta.title) return meta.title;
    } catch { /* metadata antigo não-JSON */ }
    return type.includes("finished") ? "Broadcast concluído" : "Broadcast enfileirado";
  }
  if (type.includes("error") || event.status === "error") return "Erro de envio";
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
  if (/message can't be edited|message can not be edited/i.test(text)) {
    return "A mensagem não pode mais ser editada (antiga demais ou de outro tipo).";
  }
  if (/chat_write_forbidden|write forbidden|can't send messages/i.test(text)) {
    return "O bot não pode postar neste canal. Confira se ele continua admin com permissão de postar.";
  }
  if (/user is deactivated|peer_id_invalid|user not found/i.test(text)) {
    return "Conta desativada ou inexistente — o destino não recebe mais mensagens.";
  }
  if (/message is too long|text is too long|caption is too long|media caption is too long/i.test(text)) {
    return "Texto ou legenda acima do limite do Telegram.";
  }
  if (/wrong file identifier|file reference.*expired|media_empty|failed to get http url content|wrong type of the web page content/i.test(text)) {
    return "A mídia não foi aceita pelo Telegram (arquivo inválido, expirado ou inacessível).";
  }
  if (/button_url_invalid|reply markup|inline keyboard/i.test(text)) {
    return "Um botão da mensagem é inválido (link ou formato recusado pelo Telegram).";
  }
  if (/queue.*full|fila cheia/i.test(text)) {
    return "A fila estava cheia quando o envio foi tentado.";
  }
  if (/timeout|deadline exceeded|connection reset|connection refused|network|eof/i.test(text)) {
    return "Falha de rede ao falar com o Telegram; as tentativas se esgotaram.";
  }
  if (/unsupported|not supported/i.test(text)) {
    return "Tipo de mensagem não suportado pelo bot.";
  }
  return "O Telegram recusou o envio. O retorno original está em Detalhes técnicos.";
}

/** Trecho legível: tira as tags HTML do broadcast/legenda e
 * decodifica entidades (&amp;, &lt;…) sem interpretar marcação. */
export function cleanText(raw: string): string {
  const stripped = (raw || "")
    .replace(/<br\s*\/?>/gi, " ")
    .replace(/<\/(p|div|li)>/gi, " ")
    .replace(/<[^>]*>/g, "");
  const decoder = document.createElement("textarea");
  decoder.innerHTML = stripped;
  return decoder.value.replace(/\s+/g, " ").trim();
}

function excerpt(raw: string, max = 140): string {
  const text = cleanText(raw);
  return text.length > max ? `${text.slice(0, max - 1).trimEnd()}…` : text;
}

/** Motivo da dead-letter: tradução quando conhecida; senão o
 * retorno original curto (não há JSON para abrir aqui). */
function deadReason(raw: string): string {
  if (!raw) return "";
  const translated = translateError(raw);
  if (!translated.startsWith("O Telegram recusou")) return translated;
  const clean = excerpt(raw, 160);
  return clean ? `Motivo: ${clean}` : "";
}

type Record_ = Record<string, unknown>;

function asRecord(value: unknown): Record_ {
  return value && typeof value === "object" ? (value as Record_) : {};
}

function strField(record: Record_, ...keys: string[]): string {
  for (const key of keys) {
    const value = record[key];
    if (typeof value === "string" && value) return value;
    if (typeof value === "number" && value) return String(value);
  }
  return "";
}

function numField(record: Record_, ...keys: string[]): number {
  for (const key of keys) {
    const value = Number(record[key]);
    if (Number.isFinite(value) && value !== 0) return value;
  }
  return 0;
}

/** last_error/failed_at do backend novo (snake ou camel). */
function deadError(record: Record_): { reason: string; failedAt: string } {
  return {
    reason: deadReason(strField(record, "last_error", "lastError", "error", "error_message", "reason")),
    failedAt: strField(record, "failed_at", "failedAt", "dead_at", "died_at"),
  };
}

const MEDIA_LABELS: Record<string, string> = {
  text: "Texto",
  photo: "Foto",
  video: "Vídeo",
  audio: "Áudio",
  voice: "Áudio",
  document: "Arquivo",
  animation: "GIF",
  sticker: "Sticker",
  video_note: "Vídeo redondo",
};

function mediaLabel(type: string): string {
  return MEDIA_LABELS[type] || (type ? type.replace(/_/g, " ") : "");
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
function filtersToQuery(filters: FilterState, offset: number, limit = PAGE): LogsFilters {
  const query: LogsFilters = { limit, offset };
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
  const [broadcasts, setBroadcasts] = useState<BroadcastBatch[] | null>(null);
  const [broadcastsError, setBroadcastsError] = useState(false);
  // Refresh silencioso falhou com dado na tela: mantém tudo e
  // sinaliza discreto, em vez de zerar lista/contagem.
  const [stale, setStale] = useState(false);
  const logsAbortRef = useRef<AbortController | null>(null);
  const summaryAbortRef = useRef<AbortController | null>(null);
  const deadAbortRef = useRef<AbortController | null>(null);
  const broadcastsAbortRef = useRef<AbortController | null>(null);
  const deadRef = useRef<HTMLDivElement>(null);
  const topRef = useRef<HTMLDivElement>(null);
  const logsCardRef = useRef<HTMLDivElement>(null);
  const filtersRef = useRef(filters);
  filtersRef.current = filters;
  const eventsRef = useRef(events);
  eventsRef.current = events;
  const summaryRef = useRef(summary);
  summaryRef.current = summary;
  const broadcastsRef = useRef(broadcasts);
  broadcastsRef.current = broadcasts;
  const logsLoadedRef = useRef(false);
  // Polling não atropela carga manual (filtro/carregar mais/replay);
  // refresh pedido com carga em andamento (ex.: fechou o sheet no
  // meio de um "carregar mais") fica pendente e roda ao liberar,
  // em vez de se perder até o próximo ciclo.
  const inFlightRef = useRef(0);
  const pendingRefreshRef = useRef(false);
  const refreshNowRef = useRef<() => void>(() => undefined);
  const sheetOpenRef = useRef(false);
  const track = useCallback(async (work: Promise<void>) => {
    inFlightRef.current += 1;
    try {
      await work;
    } finally {
      inFlightRef.current -= 1;
      if (inFlightRef.current === 0 && pendingRefreshRef.current) {
        pendingRefreshRef.current = false;
        refreshNowRef.current();
      }
    }
  }, []);

  // Trocar filtro rápido: aborta a busca anterior; resposta velha
  // nunca sobrescreve a lista do filtro atual. No modo silencioso
  // (polling) relê a janela inteira já aberta — do topo até onde
  // a paginação foi, com teto — em leituras de até 100: item
  // excluído some da lista (reconcilia deleções), total=0 limpa
  // tudo e a lista nunca cresce sozinha a cada ciclo. Sem
  // spinner; compensa o scroll só se o usuário não rolou durante
  // a leitura (senão a compensação brigaria com a rolagem dele).
  const loadLogs = useCallback(
    async (next: FilterState, offset: number, silent = false) => {
      logsAbortRef.current?.abort();
      const controller = new AbortController();
      logsAbortRef.current = controller;
      if (!silent) {
        if (offset === 0) setLoading(true);
        else setLoadingMore(true);
        setLogsError("");
      }
      const anchorY = window.scrollY;
      const anchorTop = logsCardRef.current?.offsetTop ?? 0;
      const anchorHeight = logsCardRef.current?.offsetHeight ?? 0;
      let userScrolled = false;
      const onScroll = () => {
        if (Math.abs(window.scrollY - anchorY) > 8) userScrolled = true;
      };
      if (silent) window.addEventListener("scroll", onScroll, { passive: true });
      try {
        let total = 0;
        let fetched: ChannelEvent[] = [];
        if (silent && offset === 0) {
          const windowSize = Math.min(
            MAX_RENDERED_LOGS,
            Math.max(PAGE, eventsRef.current.length),
          );
          const first = await fetchAdminLogs(
            filtersToQuery(next, 0, Math.min(LOGS_FETCH_CHUNK, windowSize)),
            controller.signal,
          );
          total = first.total;
          fetched = first.events;
          const target = Math.min(windowSize, total);
          const rest: Promise<{ events: ChannelEvent[] }>[] = [];
          for (let at = LOGS_FETCH_CHUNK; at < target; at += LOGS_FETCH_CHUNK) {
            rest.push(
              fetchAdminLogs(
                filtersToQuery(next, at, Math.min(LOGS_FETCH_CHUNK, target - at)),
                controller.signal,
              ),
            );
          }
          for (const page of await Promise.all(rest)) fetched = [...fetched, ...page.events];
        } else {
          const limit =
            offset === 0
              ? PAGE
              : Math.min(PAGE, Math.max(0, MAX_RENDERED_LOGS - eventsRef.current.length));
          const result = await fetchAdminLogs(
            filtersToQuery(next, offset, limit),
            controller.signal,
          );
          total = result.total;
          fetched = result.events;
        }
        if (controller.signal.aborted) return false;
        setTotal(total);
        logsLoadedRef.current = true;
        setEvents((prev) => {
          if (total === 0) return [];
          if (offset !== 0) {
            const seen = new Set(prev.map((event) => event.id));
            return [...prev, ...fetched.filter((event) => !seen.has(event.id))].slice(
              0,
              Math.min(MAX_RENDERED_LOGS, total),
            );
          }
          const seen = new Set<string>();
          return fetched
            .filter((event) => {
              if (seen.has(event.id)) return false;
              seen.add(event.id);
              return true;
            })
            .slice(0, Math.min(MAX_RENDERED_LOGS, total));
        });
        setLogsError("");
        if (silent && anchorY > 400 && !userScrolled && Math.abs(window.scrollY - anchorY) <= 8) {
          const settledY = window.scrollY;
          requestAnimationFrame(() =>
            requestAnimationFrame(() => {
              const card = logsCardRef.current;
              if (!card || Math.abs(window.scrollY - settledY) > 8) return;
              const delta = card.offsetTop - anchorTop + (card.offsetHeight - anchorHeight);
              if (delta !== 0) window.scrollTo({ top: anchorY + delta });
            }),
          );
        }
        return true;
      } catch (err) {
        if (!isAbortError(err)) {
          if (silent && logsLoadedRef.current) setStale(true);
          else setLogsError(err instanceof Error ? err.message : "Erro ao carregar os logs");
        }
        return false;
      } finally {
        if (silent) window.removeEventListener("scroll", onScroll);
        if (!controller.signal.aborted && !silent) {
          setLoading(false);
          setLoadingMore(false);
        }
      }
    },
    [],
  );

  const loadDead = useCallback(async (silent = false) => {
    deadAbortRef.current?.abort();
    const controller = new AbortController();
    deadAbortRef.current = controller;
    // Só o que a tela renderiza por fila; a contagem completa vem
    // no `total` — payload do polling bem menor, número intacto.
    const [broadcast, channelpost] = await Promise.all([
      fetchDeadLetters("broadcast", DEAD_RENDERED, controller.signal).catch(() => null),
      fetchDeadLetters("channelpost", DEAD_RENDERED, controller.signal).catch(() => null),
    ]);
    if (controller.signal.aborted) return false;
    // Erro de leitura não vira "0 itens": fila que falhou mantém
    // o retrato anterior.
    if ((broadcast === null || channelpost === null) && silent) setStale(true);
    setDead((prev) => ({
      broadcast: broadcast ?? prev.broadcast,
      channelpost: channelpost ?? prev.channelpost,
    }));
    return broadcast !== null && channelpost !== null;
  }, []);

  const loadSummary = useCallback(async (silent = false) => {
    summaryAbortRef.current?.abort();
    const controller = new AbortController();
    summaryAbortRef.current = controller;
    try {
      setSummary(await fetchMonitoringSummary(controller.signal));
      setSummaryError("");
      return true;
    } catch (err) {
      if (!isAbortError(err)) {
        if (silent && summaryRef.current) setStale(true);
        else {
          setSummaryError(
            err instanceof Error ? err.message : "Erro ao carregar o monitoramento",
          );
        }
      }
      return false;
    }
  }, []);

  const loadBroadcasts = useCallback(async (silent = false) => {
    broadcastsAbortRef.current?.abort();
    const controller = new AbortController();
    broadcastsAbortRef.current = controller;
    try {
      setBroadcasts(await fetchAdminBroadcasts(20, controller.signal));
      setBroadcastsError(false);
      return true;
    } catch (err) {
      if (!isAbortError(err)) {
        if (silent && broadcastsRef.current) setStale(true);
        else setBroadcastsError(true);
      }
      return false;
    }
  }, []);

  useEffect(() => {
    void track(
      Promise.all([
        loadSummary(),
        loadDead(),
        loadBroadcasts(),
        loadLogs(filtersRef.current, 0),
      ]).then(() => undefined),
    );
    return () => {
      logsAbortRef.current?.abort();
      summaryAbortRef.current?.abort();
      deadAbortRef.current?.abort();
      broadcastsAbortRef.current?.abort();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loadSummary, loadDead, loadBroadcasts, loadLogs, track]);

  // Polling silencioso ~12s: pausa com aba oculta (hook) e com
  // sheet/diálogo aberto ou ação em andamento; ao despausar
  // (fechar sheet) ou voltar à aba, o hook chama na hora. Erro
  // mantém os dados e acende o aviso discreto, sucesso limpa.
  const sheetOpen = filtersOpen || selected !== null || confirm !== null || busyQueue !== "";
  sheetOpenRef.current = sheetOpen;
  const refreshNow = useCallback(() => {
    if (inFlightRef.current > 0 || sheetOpenRef.current) {
      pendingRefreshRef.current = true;
      return;
    }
    pendingRefreshRef.current = false;
    void track(
      Promise.all([
        loadSummary(true),
        loadDead(true),
        loadBroadcasts(true),
        loadLogs(filtersRef.current, 0, true),
      ]).then((results) => {
        // Aviso discreto só some quando tudo volta a responder.
        if (results.every(Boolean)) setStale(false);
      }),
    );
  }, [loadSummary, loadDead, loadBroadcasts, loadLogs, track]);
  refreshNowRef.current = refreshNow;
  useSilentPolling(POLL_MS, refreshNow, { paused: sheetOpen });

  const applyFilters = (next: FilterState) => {
    setFilters(next);
    void track(loadLogs(next, 0).then(() => undefined));
  };

  const scrollToDead = () => deadRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  const scrollTop = () => topRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });

  // Contagem de fila desconhecida (null/ausente no summary, ex.:
  // Redis fora) mostra "—", nunca um 0 falso; antes da primeira
  // carga idem. Filas separadas quando o backend manda; senão,
  // o total único legado.
  const knownCount = (value: number | null | undefined): number | null =>
    typeof value === "number" && Number.isFinite(value) ? value : null;
  const deadBroadcast = dead.broadcast?.total ?? knownCount(summary?.deadLettersBroadcast);
  const deadChannelPost =
    dead.channelpost?.total ?? knownCount(summary?.deadLettersChannelPost);
  const deadTotal =
    deadBroadcast !== null && deadChannelPost !== null
      ? deadBroadcast + deadChannelPost
      : null;
  const queueBroadcast = knownCount(summary?.queueBroadcastPending);
  const queueChannelPost = knownCount(summary?.queueChannelPostPending);
  const hasQueueSplit = queueBroadcast !== null && queueChannelPost !== null;
  const queuePending = hasQueueSplit
    ? queueBroadcast + queueChannelPost
    : knownCount(summary?.queuePending);
  const queuePendingLabel =
    queuePending === null ? "—" : queuePending.toLocaleString("pt-BR");
  const deadTotalLabel = deadTotal === null ? "—" : String(deadTotal);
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

      {summaryError && !summary && <p className="adm-error-box">{summaryError}</p>}
      {stale && (
        <p className="adm-stale" role="status">
          <TriangleAlert size={14} aria-hidden /> Não consegui atualizar agora — mostrando os
          últimos dados.
        </p>
      )}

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
          aria-label={`Na fila agora: ${queuePendingLabel}. Toque para ver as dead-letters.`}
          onClick={scrollToDead}
        >
          <span className="adm-metric-icon" aria-hidden>
            <Clock size={19} />
          </span>
          <span className="adm-metric-value" style={{ display: "block" }}>
            {queuePendingLabel}
          </span>
          <span className="adm-metric-label" style={{ display: "block" }}>Na fila agora</span>
          <span className="adm-metric-sub">
            {queueBroadcast !== null || queueChannelPost !== null
              ? `Broadcast ${queueBroadcast === null ? "—" : queueBroadcast.toLocaleString("pt-BR")} · Posts de canal ${queueChannelPost === null ? "—" : queueChannelPost.toLocaleString("pt-BR")}`
              : queuePending === null
                ? "Contagem da fila indisponível · toque para ver as dead-letters"
                : "Aguardando envio · toque para ver as dead-letters"}
          </span>
        </button>
        <button
          type="button"
          className={`adm-metric adm-metric-btn adm-metric-wide${deadTotal !== null && deadTotal > 0 ? " adm-metric-err" : ""}`}
          aria-label={`Dead-letters: ${deadTotalLabel}. Toque para revisar.`}
          onClick={scrollToDead}
        >
          <span className="adm-metric-icon" aria-hidden>
            <Wrench size={19} />
          </span>
          <span className="adm-metric-wide-main">
            <span className="adm-metric-value" style={{ display: "block" }}>{deadTotalLabel}</span>
            <span className="adm-metric-label" style={{ display: "block" }}>Dead-letters</span>
            <span className="adm-metric-sub">Envios que morreram na fila · toque para revisar</span>
          </span>
        </button>
      </div>

      <p className="adm-hint">
        Resumo do painel. As métricas vivas do Prometheus (/metrics) seguem intactas, sem passar por aqui.
      </p>

      <BroadcastsCard
        broadcasts={broadcasts}
        loadError={broadcastsError}
        queuePending={queueBroadcast}
        personName={personName}
      />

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
          aria-label={`Na fila agora: ${queuePendingLabel}. Toque para ver as dead-letters.`}
          onClick={scrollToDead}
        >
          <span className="adm-mbar-value">{queuePendingLabel}</span>
          <span className="adm-mbar-label">Na fila</span>
        </button>
        <button
          type="button"
          className={`adm-mbar-btn${deadTotal !== null && deadTotal > 0 ? " adm-mbar-err" : ""}`}
          aria-label={`Dead-letters: ${deadTotalLabel}. Toque para revisar.`}
          onClick={scrollToDead}
        >
          <span className="adm-mbar-value">{deadTotalLabel}</span>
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
        <div className="adm-card" ref={logsCardRef}>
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
          {events.length < total && events.length < MAX_RENDERED_LOGS ? (
            <button
              type="button"
              className="adm-btn-soft"
              style={{ marginTop: 10 }}
              disabled={loadingMore}
              onClick={() => void track(loadLogs(filters, events.length).then(() => undefined))}
            >
              {loadingMore ? "Carregando…" : `Carregar mais logs (restam ${(total - events.length).toLocaleString("pt-BR")})`}
            </button>
          ) : events.length < total ? (
            <p className="adm-hint" style={{ textAlign: "center" }}>
              Mostrando os {MAX_RENDERED_LOGS} mais recentes. Use os filtros para achar registros
              mais antigos.
            </p>
          ) : (
            <p className="adm-hint" style={{ textAlign: "center" }}>Fim dos registros.</p>
          )}
        </div>
      )}

      <div ref={deadRef} className="adm-anchor" />
      <div className="adm-sec-head">
        <h3 className="adm-sec-title">Dead-letters</h3>
        <span className="adm-count">{deadTotal === null ? "—" : `${deadTotal} ${deadTotal === 1 ? "item parado" : "itens parados"}`}</span>
      </div>
      <p className="adm-hint" style={{ marginTop: 0 }}>
        Envios que falharam e saíram da fila. Replay devolve o item para a fila; limpar descarta sem reenvio.
      </p>

      {(["broadcast", "channelpost"] as DeadLetterQueue[]).map((queue) => {
        const list = dead[queue];
        const label = queue === "broadcast" ? "Broadcast" : "Posts de canal (channelpost)";
        const count =
          list?.total ?? (queue === "broadcast" ? deadBroadcast : deadChannelPost);
        const queueWait =
          queue === "broadcast" ? queueBroadcast : queueChannelPost;
        return (
          <div key={queue} className="adm-card">
            <div className="adm-row">
              <span className="adm-row-main">
                <span className="adm-row-title">{label}</span>
                <span className="adm-row-sub">
                  {count === null
                    ? "Contagem indisponível agora"
                    : count === 0
                      ? "Nenhum item parado"
                      : `${count} ${count === 1 ? "item" : "itens"}`}
                  {queueWait !== null
                    ? ` · ${queueWait.toLocaleString("pt-BR")} aguardando na fila`
                    : ""}
                </span>
              </span>
              <span className="adm-count">{count === null ? "—" : count}</span>
            </div>
            {list && list.items.length > 0 && (
              <div className="adm-divide" style={{ marginTop: 12 }}>
                {list.items.slice(0, DEAD_RENDERED).map((item, i) => (
                  <DeadItem
                    key={i}
                    queue={queue}
                    item={item}
                    channelName={channelName}
                    personName={personName}
                  />
                ))}
              </div>
            )}
            {count !== null && count > 0 && (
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

/* Card de broadcasts: progresso ao vivo do lote ativo e
 * resultado dos recentes (polling do Monitoramento cobre). */
function broadcastTargetLabel(target: string): string {
  switch (target) {
    case "users":
      return "Todos os usuários";
    case "channels":
      return "Todos os canais";
    case "user_ids":
      return "Usuários selecionados";
    case "channel_ids":
      return "Canais selecionados";
    case "single":
      return "Suporte (usuário)";
    case "all":
    case "both":
      return "Usuários e canais";
    default:
      return target || "Broadcast";
  }
}

function broadcastStatus(
  batch: BroadcastBatch,
  now: number = Date.now(),
): { label: string; kind: "ok" | "err" | "warn" | "info"; active: boolean } {
  const status = (batch.status || "").toLowerCase();
  const dispatching = batch.enqueued < 0 || /dispatch/.test(status);
  const candidate =
    !batch.finishedAt &&
    !/finish|done|complete/.test(status) &&
    (batch.pending > 0 ||
      dispatching ||
      /run|send|active|progress|queue|pending|enqueu/.test(status));
  if (candidate) {
    // Corte por idade: lote ativo velho demais não fica
    // "Enviando" eterno — vai para o histórico como travado
    // (só a leitura da tela; o lote em si não é alterado).
    const created = Date.parse(batch.createdAt);
    const age = Number.isFinite(created) ? now - created : 0;
    const stuckAfter = dispatching
      ? BROADCAST_DISPATCH_STUCK_MS
      : BROADCAST_RUNNING_STUCK_MS;
    if (age > stuckAfter) return { label: "Travado", kind: "warn", active: false };
    return {
      label: dispatching
        ? "Preparando envio"
        : /queue|pending|enqueu/.test(status) && batch.sent === 0
          ? "Na fila"
          : "Enviando",
      kind: "info",
      active: true,
    };
  }
  if (/fail|error|cancel/.test(status)) {
    return { label: "Falhou", kind: "err", active: false };
  }
  // Descarte só do dispatch (blacklist/inalcançável/desconhecido
  // que nem entrou na fila) não é falha do envio: "com falhas"
  // só com failed ou descarte na revalidação do job. O descarte
  // do job sai da conta enqueued - desfechos - pendentes; sem
  // enqueued válido, usa dispatchDiscarded se o backend expuser.
  const jobDiscarded =
    batch.enqueued >= 0
      ? Math.max(
          0,
          batch.enqueued -
            batch.sent -
            batch.failed -
            batch.unreachable -
            Math.max(0, batch.pending),
        )
      : typeof batch.dispatchDiscarded === "number"
        ? Math.max(0, batch.discarded - batch.dispatchDiscarded)
        : 0;
  if (batch.failed > 0 || jobDiscarded > 0) {
    return { label: "Concluído com falhas", kind: "warn", active: false };
  }
  return { label: "Concluído", kind: "ok", active: false };
}

/** Progresso coerente: `discarded` da API já inclui o descarte
 * do dispatch, então o denominador é `total` (= enqueued +
 * descarte de dispatch) — com `enqueued` o feito passava do
 * denominador. Se o backend expuser dispatchDiscarded e o total
 * vier zerado, o denominador sai de enqueued + dispatch. Feito
 * = denominador - pendentes (o descarte de dispatch já está
 * resolvido), sempre entre 0 e o denominador: nunca passa de
 * 100% antes de terminar. */
function broadcastProgress(batch: BroadcastBatch): {
  done: number;
  denominator: number;
  pct: number;
} {
  const dispatchDiscarded =
    typeof batch.dispatchDiscarded === "number" && Number.isFinite(batch.dispatchDiscarded)
      ? Math.max(0, batch.dispatchDiscarded)
      : null;
  const denominator =
    batch.total > 0
      ? batch.total
      : dispatchDiscarded !== null && batch.enqueued > 0
        ? batch.enqueued + dispatchDiscarded
        : Math.max(0, batch.enqueued);
  const done =
    denominator > 0
      ? Math.min(denominator, Math.max(0, denominator - Math.max(0, batch.pending)))
      : 0;
  const pct = denominator > 0 ? Math.round((done / denominator) * 100) : 0;
  return { done, denominator, pct };
}

/** Total de descartados para exibição: hoje `discarded` já soma
 * dispatch + revalidação; se o backend expor dispatchDiscarded
 * com `discarded` só do job, soma os dois (a conta do job sai de
 * enqueued - desfechos - pendentes). */
function broadcastDiscardedTotal(batch: BroadcastBatch): number {
  const dispatchDiscarded =
    typeof batch.dispatchDiscarded === "number" && Number.isFinite(batch.dispatchDiscarded)
      ? Math.max(0, batch.dispatchDiscarded)
      : 0;
  if (dispatchDiscarded === 0 || batch.enqueued < 0) return batch.discarded;
  const jobDiscarded = Math.max(
    0,
    batch.enqueued -
      batch.sent -
      batch.failed -
      batch.unreachable -
      Math.max(0, batch.pending),
  );
  return batch.discarded === jobDiscarded
    ? jobDiscarded + dispatchDiscarded
    : batch.discarded;
}

function deleteAfterLabel(minutes: number): string {
  if (minutes < 60) return `exclui após ${minutes} min`;
  const hours = Math.round((minutes / 60) * 10) / 10;
  return `exclui após ${String(hours).replace(".", ",")} h`;
}

function BroadcastsCard({
  broadcasts,
  loadError,
  queuePending,
  personName,
}: {
  broadcasts: BroadcastBatch[] | null;
  loadError: boolean;
  queuePending: number | null;
  personName: (id: number) => string;
}) {
  const now = Date.now();
  const active = (broadcasts ?? []).filter((b) => broadcastStatus(b, now).active);
  const history = (broadcasts ?? [])
    .filter((b) => !broadcastStatus(b, now).active)
    .slice(0, 6);
  return (
    <>
      <div className="adm-sec-head">
        <h3 className="adm-sec-title">Broadcasts</h3>
        <span className="adm-count">
          {active.length > 0
            ? `${active.length} em andamento`
            : queuePending !== null && queuePending > 0
              ? `${queuePending.toLocaleString("pt-BR")} na fila`
              : "recentes"}
        </span>
      </div>
      <div className="adm-card">
        {broadcasts === null && !loadError ? (
          <p className="adm-hint" style={{ marginTop: 0 }}>
            <Loader2 size={15} className="adm-spin" aria-hidden /> Carregando broadcasts…
          </p>
        ) : loadError && broadcasts === null ? (
          <p className="adm-hint" style={{ marginTop: 0 }}>
            Não consegui carregar os broadcasts agora. A próxima atualização tenta de novo.
          </p>
        ) : (broadcasts ?? []).length === 0 ? (
          <p className="adm-hint" style={{ marginTop: 0 }}>
            Nenhum broadcast ainda. Os envios aparecem aqui com o progresso.
          </p>
        ) : (
          <div className="adm-divide">
            {active.map((batch) => (
              <BroadcastProgress key={batch.id} batch={batch} personName={personName} />
            ))}
            {history.map((batch) => {
              const status = broadcastStatus(batch, now);
              const discarded = broadcastDiscardedTotal(batch);
              const actor = batch.actorId ? personName(batch.actorId) : "";
              return (
                <div key={batch.id} className="adm-row">
                  <span
                    aria-hidden
                    className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full"
                    style={{ background: "var(--surface-soft)", color: "var(--accent)" }}
                  >
                    <Megaphone size={18} />
                  </span>
                  <span className="adm-row-main">
                    <span className="adm-row-title">{broadcastTargetLabel(batch.target)}</span>
                    <span className="adm-row-sub">
                      {formatDateTime(batch.createdAt)}
                      {actor ? ` · por ${actor}` : ""}
                      {batch.deleteAfterMinutes ? ` · ${deleteAfterLabel(batch.deleteAfterMinutes)}` : ""}
                    </span>
                    <span className="adm-row-sub">
                      {batch.sent.toLocaleString("pt-BR")} enviados ·{" "}
                      {batch.unreachable.toLocaleString("pt-BR")} inalcançáveis ·{" "}
                      {batch.failed.toLocaleString("pt-BR")} falhas
                      {discarded > 0
                        ? ` · ${discarded.toLocaleString("pt-BR")} descartados`
                        : ""}
                      {batch.pending > 0
                        ? ` · ${batch.pending.toLocaleString("pt-BR")} na fila`
                        : ""}
                    </span>
                  </span>
                  <AdmBadge kind={status.kind}>{status.label}</AdmBadge>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </>
  );
}

function BroadcastProgress({
  batch,
  personName,
}: {
  batch: BroadcastBatch;
  personName: (id: number) => string;
}) {
  const status = broadcastStatus(batch);
  const actor = batch.actorId ? personName(batch.actorId) : "";
  const { done, denominator, pct } = broadcastProgress(batch);
  const stats: [string, string][] = [
    ["Enviados", batch.sent.toLocaleString("pt-BR")],
    ["Inalcançáveis", batch.unreachable.toLocaleString("pt-BR")],
    ["Falhas", batch.failed.toLocaleString("pt-BR")],
    // Durante o dispatch ainda não há contagem de fila.
    ["Na fila", batch.enqueued < 0 ? "—" : batch.pending.toLocaleString("pt-BR")],
  ];
  return (
    <div>
      <div className="adm-row">
        <span
          aria-hidden
          className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full"
          style={{ background: "var(--info-bg)", color: "var(--info-text)" }}
        >
          <Megaphone size={18} />
        </span>
        <span className="adm-row-main">
          <span className="adm-row-title">{broadcastTargetLabel(batch.target)}</span>
          <span className="adm-row-sub">
            {formatDateTime(batch.createdAt)}
            {actor ? ` · por ${actor}` : ""}
            {batch.deleteAfterMinutes ? ` · ${deleteAfterLabel(batch.deleteAfterMinutes)}` : ""}
          </span>
        </span>
        <AdmBadge kind={status.kind}>{status.label}</AdmBadge>
      </div>
      <div
        className="adm-bar"
        role="progressbar"
        aria-label={`Progresso do broadcast: ${pct}%`}
        aria-valuenow={pct}
        aria-valuemin={0}
        aria-valuemax={100}
        style={{ marginTop: 12 }}
      >
        <div className="adm-bar-fill adm-bar-anim" style={{ width: `${pct}%` }} />
      </div>
      <p className="adm-hint" style={{ marginTop: 6 }}>
        {denominator > 0
          ? `${done.toLocaleString("pt-BR")} de ${denominator.toLocaleString("pt-BR")} (${pct}%)`
          : "Preparando a lista de destinatários…"}
        {broadcastDiscardedTotal(batch) > 0
          ? ` · ${broadcastDiscardedTotal(batch).toLocaleString("pt-BR")} descartados`
          : ""}
      </p>
      <div className="adm-bc-stats">
        {stats.map(([label, value]) => (
          <div key={label} className="adm-bc-stat">
            <span className="adm-bc-value">{value}</span>
            <span className="adm-bc-label">{label}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

/* Dead-letter legível por fila, a partir do shape real do job:
 * broadcast = {chat_id, text (HTML), media_type, attempts,
 * enqueued_at, last_error?, failed_at?}; channelpost =
 * {update.channel_post{chat{id,title}, message_id, text/caption},
 * message_type, is_media_group, group_messages[], attempts,
 * enqueued_at, last_error?, failed_at?}. */
function DeadItem({
  queue,
  item,
  channelName,
  personName,
}: {
  queue: DeadLetterQueue;
  item: unknown;
  channelName: (id: number) => string;
  personName: (id: number) => string;
}) {
  const record = asRecord(item);
  const { reason, failedAt } = deadError(record);
  const attempts = numField(record, "attempts");
  const enqueuedAt = strField(record, "enqueued_at", "enqueuedAt");
  const meta = [
    attempts > 0 ? `${attempts} ${attempts === 1 ? "tentativa" : "tentativas"}` : "tentativas esgotadas",
    enqueuedAt ? `entrou ${formatDateTime(enqueuedAt).toLowerCase()}` : "",
    failedAt ? `morreu ${formatDateTime(failedAt).toLowerCase()}` : "",
  ]
    .filter(Boolean)
    .join(" · ");

  let title = "Item da fila";
  let copyId = 0;
  let badges: string[] = [];
  let text = "";
  let extra = "";

  if (queue === "broadcast") {
    const chatId = numField(record, "chat_id", "chatId");
    copyId = chatId;
    title =
      (chatId > 0 ? personName(chatId) : chatId < 0 ? channelName(chatId) : "") ||
      (chatId ? `Destino ${chatId}` : "Broadcast");
    const media = mediaLabel(strField(record, "media_type", "mediaType"));
    if (media && media !== "Texto") badges = [media];
    text = excerpt(strField(record, "text", "caption"));
    const deleteAfter = numField(record, "delete_after_minutes", "deleteAfterMinutes");
    if (deleteAfter > 0) extra = deleteAfterLabel(deleteAfter);
  } else {
    const update = asRecord(record.update);
    const post = asRecord(
      update.channel_post ?? update.edited_channel_post ?? update.message,
    );
    const chat = asRecord(post.chat);
    const chatId = numField(chat, "id") || numField(record, "chat_id", "chatId");
    copyId = chatId;
    title =
      strField(chat, "title") ||
      (chatId ? channelName(chatId) : "") ||
      (chatId ? `Canal ${chatId}` : "Post de canal");
    const group = Array.isArray(record.group_messages) ? record.group_messages : [];
    const isAlbum =
      record.is_media_group === true ||
      Boolean(strField(record, "media_group_id", "mediaGroupId")) ||
      group.length > 1 ||
      Boolean(strField(post, "media_group_id"));
    let type = strField(record, "message_type", "messageType");
    if (!type) {
      type =
        ["photo", "video", "audio", "document", "animation", "sticker", "voice"].find(
          (key) => post[key] !== undefined,
        ) || (strField(post, "text") ? "text" : "");
    }
    const label = mediaLabel(type);
    if (label) badges.push(label);
    if (isAlbum) badges.push(group.length > 1 ? `Álbum · ${group.length} itens` : "Álbum");
    const groupCaption = group
      .map((entry) => strField(asRecord(entry), "caption"))
      .find(Boolean);
    text = excerpt(
      strField(post, "text", "caption") || groupCaption || strField(record, "text", "caption"),
    );
    const messageId =
      numField(post, "message_id", "messageId") || numField(record, "message_id", "messageId");
    if (messageId) extra = `mensagem ${messageId}`;
  }

  return (
    <div className="adm-row" style={{ alignItems: "flex-start" }}>
      <span
        aria-hidden
        className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full"
        style={{ background: "var(--error-bg)", color: "var(--error-text)" }}
      >
        <Wrench size={18} />
      </span>
      <span className="adm-row-main">
        <span className="adm-row-title">{title}</span>
        {badges.length > 0 && (
          <span className="adm-badges" style={{ marginTop: 4 }}>
            {badges.map((badge) => (
              <AdmBadge key={badge} kind="info">
                {badge}
              </AdmBadge>
            ))}
          </span>
        )}
        {text && <span className="adm-row-sub adm-clamp2">{text}</span>}
        {reason && (
          <span className="adm-row-sub" style={{ color: "var(--error-text)" }}>
            {reason}
          </span>
        )}
        <span className="adm-row-sub">
          {[extra, meta].filter(Boolean).join(" · ")}
        </span>
      </span>
      {copyId !== 0 && <CopyId id={copyId} label={title} />}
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
    [
      "Status",
      event.status === "error"
        ? "Erro"
        : event.status === "success"
          ? "Sucesso"
          : event.status === "info"
            ? "Informação"
            : event.status === "skipped"
              ? "Ignorado"
              : event.status,
    ],
  ];
  // Broadcast (enfileirado/concluído/exclusão automática):
  // contadores do metadata em linhas legíveis, não só no JSON.
  const eventType = event.eventType || "";
  if (eventType.includes("broadcast")) {
    const autoDelete =
      eventType.includes("auto_delete") || eventType.includes("auto-delete");
    if (typeof metadata.target === "string" && metadata.target) {
      // Auditoria grava "target:users" ou "broadcast:<id>"; o
      // destino legível é o alvo sem prefixo (finished/auto-delete
      // já mandam o alvo puro no metadata).
      const target = metadata.target.replace(/^target:/, "");
      if (!target.startsWith("broadcast:")) {
        rows.push(["Destino", broadcastTargetLabel(target)]);
      }
    }
    const counters: [string, string][] = autoDelete
      ? [
          ["deleted", "Mensagens excluídas"],
          ["failed", "Falhas ao excluir"],
          ["enqueued", "Enfileirados"],
        ]
      : [
          ["total", "Total de destinatários"],
          ["enqueued", "Enfileirados"],
          ["sent", "Enviados"],
          ["unreachable", "Inalcançáveis"],
          ["failed", "Falhas"],
          ["discarded", "Descartados"],
        ];
    for (const [key, label] of counters) {
      const value = metadata[key];
      if (typeof value === "number" && Number.isFinite(value)) {
        rows.push([label, value.toLocaleString("pt-BR")]);
      }
    }
    const deleteAfter = metadata.delete_after_minutes;
    if (typeof deleteAfter === "number" && deleteAfter > 0) {
      rows.push(["Exclusão automática", deleteAfterLabel(deleteAfter)]);
    }
  }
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
