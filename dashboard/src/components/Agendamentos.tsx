import { useState } from "react";
import {
  CalendarClock,
  ChevronLeft,
  Loader2,
  Pause,
  Pencil,
  Play,
  Plus,
  Trash2,
} from "lucide-react";
import {
  channelSchedules,
  deleteSchedule,
  parseSchedulePost,
  patchSchedule,
  scheduleMediaUrl,
  updateScheduleStatus,
  type ScheduleDTO,
  type SchedulePatch,
  type SchedulePostButton,
  type ScheduleType,
} from "../api/schedules";
import type { ChannelDTO } from "../types.generated";
import {
  WEEKDAY_SHORT,
  formatNextRun,
  parseDateTime,
  scheduleTypeLabel,
  scheduleWeekday,
  toDateInputValue,
  toTimeInputValue,
} from "../lib/scheduleFormat";
import { BottomSheet } from "./BottomSheet";
import { TelegramPreview, type PreviewButton, type PreviewMedia } from "./TelegramPreview";
import { toast } from "./Toast";

/* Tela Agendamentos do canal (sem aba no footer: entrada pelo card
 * "Próximo agendamento" do overview, rota /dashboard/:id/agendamentos,
 * footer visível com Início marcado). Lista com selo de tipo,
 * próximo envio legível e Pendente/Pausado; toque no card abre o
 * preview Telegram somente leitura; Editar/Pausar-Retomar/Excluir
 * com confirmação na exclusão. */

/** Ícone e rótulo da mídia do card/preview, por tipo. */
function mediaInfo(mediaType?: string): { icon: string; label: string } {
  switch (mediaType) {
    case "video":
      return { icon: "🎬", label: "Vídeo" };
    case "photo":
      return { icon: "🖼️", label: "Foto" };
    case "animation":
    case "gif":
      return { icon: "🎞️", label: "GIF" };
    case "audio":
    case "voice":
      return { icon: "🎵", label: "Áudio" };
    case "sticker":
      return { icon: "🏷️", label: "Sticker" };
    default:
      return { icon: "📄", label: "Arquivo" };
  }
}

/** Nome gerado (uuid/hex longo) nunca aparece cru na tela. */
function cleanMediaName(name: string | undefined, fallback: string): string {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return fallback;
  const base = trimmed.replace(/\.[a-z0-9]+$/i, "");
  if (/^[0-9a-f]{8}-[0-9a-f-]{12,}$/i.test(base) || /^[0-9a-f]{24,}$/i.test(base)) {
    return fallback;
  }
  return trimmed;
}

function isVisualMedia(mediaType?: string): boolean {
  return ["photo", "video", "animation", "gif", "sticker"].includes(mediaType ?? "");
}

/** Mídia do preview: imagem/vídeo de verdade via proxy do file_id;
 * bloco de arquivo só para documento/áudio. */
function previewMediaOf(
  schedule: ScheduleDTO,
  mediaType: string | undefined,
  mediaName: string | undefined,
): PreviewMedia | null {
  if (!mediaType && !mediaName) return null;
  const url = scheduleMediaUrl(schedule.id);
  switch (mediaType) {
    case "photo":
    case "sticker":
      return { kind: "photo", url };
    case "video":
    case "animation":
    case "gif":
      return { kind: "video", url };
    default:
      return {
        kind: "document",
        name: cleanMediaName(mediaName, mediaInfo(mediaType).label),
        sizeLabel: mediaInfo(mediaType).label,
      };
  }
}

/** Nome específico do post agendado: trecho do texto (sem símbolos
 * de formatação), legenda do canal quando o post a usa, ou o tipo
 * da mídia — nunca só "Post agendado" genérico havendo conteúdo. */
function scheduleTitle(
  schedule: ScheduleDTO,
  channel: ChannelDTO,
): string {
  const post = parseSchedulePost(schedule);
  const clean = (value: string) =>
    value
      .replace(/<tg-emoji[^>]*>(.*?)<\/tg-emoji>/gi, "$1")
      .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
      .replace(/[*_~`|]/g, "")
      .replace(/<\/?u>/g, "")
      .replace(/\s+/g, " ")
      .trim();
  const fromText = clean(post.text || schedule.previewText || "");
  if (fromText) return fromText;
  if (post.useChannelCaption) {
    const fromCaption = clean(channel.defaultCaption?.caption ?? "");
    if (fromCaption) return fromCaption;
  }
  if (post.mediaType || post.mediaName) return mediaInfo(post.mediaType).label;
  return "Post agendado";
}

/** Agrupa botões por linha (row); sem row, cada um na sua linha. */
function buttonRowsOf(buttons: SchedulePostButton[]): PreviewButton[][] {
  const rows = new Map<number, PreviewButton[]>();
  let ownRow =
    buttons.reduce((max, b) => (typeof b.row === "number" ? Math.max(max, b.row) : max), -1) + 1;
  for (const button of buttons) {
    const row = typeof button.row === "number" ? button.row : ownRow++;
    const line = rows.get(row) ?? [];
    line.push({ name: button.name, url: button.url, style: button.style });
    rows.set(row, line);
  }
  return [...rows.entries()].sort(([a], [b]) => a - b).map(([, row]) => row);
}

/** Grade de botões do canal (positionY/X), como no preview do "+". */
function channelButtonRows(channel: ChannelDTO): PreviewButton[][] {
  const byRow = new Map<number, NonNullable<ChannelDTO["buttons"]>>();
  for (const button of channel.buttons ?? []) {
    const row = byRow.get(button.positionY) ?? [];
    row.push(button);
    byRow.set(button.positionY, row);
  }
  return [...byRow.entries()]
    .sort(([a], [b]) => a - b)
    .map(([, row]) =>
      [...row]
        .sort((a, b) => a.positionX - b.positionX)
        .map((b) => ({ name: b.nameButton, url: b.buttonUrl, style: b.style })),
    );
}

interface Props {
  channel: ChannelDTO;
  /** Todos os agendamentos do usuário; filtra o canal aqui. */
  schedules: ScheduleDTO[];
  onBack: () => void;
  /** Recarrega a lista (overview e esta tela ficam coerentes). */
  onChanged: () => Promise<void> | void;
  /** Atalho do estado vazio: abre a janela do "+". */
  onNewPost: () => void;
}

export function Agendamentos({ channel, schedules, onBack, onChanged, onNewPost }: Props) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<ScheduleDTO | null>(null);
  const [previewing, setPreviewing] = useState<ScheduleDTO | null>(null);
  const [editing, setEditing] = useState<ScheduleDTO | null>(null);

  const list = channelSchedules(schedules, channel.id);
  const activeCount = list.filter(
    (s) => s.status === "pending" || s.status === "processing",
  ).length;
  const pausedCount = list.filter((s) => s.status === "paused").length;
  const countLabel =
    pausedCount > 0
      ? `${activeCount} ${activeCount === 1 ? "ativo" : "ativos"} · ${pausedCount} ${
          pausedCount === 1 ? "pausado" : "pausados"
        }`
      : `${activeCount} ${activeCount === 1 ? "ativo" : "ativos"}`;

  const toggleStatus = async (schedule: ScheduleDTO) => {
    if (busyId) return;
    const next = schedule.status === "paused" ? "pending" : "paused";
    setBusyId(schedule.id);
    try {
      await updateScheduleStatus(schedule.id, next);
      toast.success(next === "paused" ? "Agendamento pausado" : "Agendamento retomado");
      await onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao atualizar o agendamento.");
    } finally {
      setBusyId(null);
    }
  };

  const remove = async (schedule: ScheduleDTO) => {
    if (busyId) return;
    setBusyId(schedule.id);
    try {
      await deleteSchedule(schedule.id);
      toast.success("Agendamento excluído");
      setConfirmDelete(null);
      await onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao excluir o agendamento.");
    } finally {
      setBusyId(null);
    }
  };

  return (
    <section aria-label="Agendamentos" className="flex flex-col gap-2.5">
      <button
        type="button"
        onClick={onBack}
        className="flex min-h-[44px] items-center gap-1 self-start font-extrabold text-[var(--accent)]"
      >
        <ChevronLeft size={20} /> Overview
      </button>

      <div className="mb-2 flex items-end justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-lg font-black text-[var(--text)]">Agendamentos</h2>
          <p className="mt-1 truncate text-sm font-semibold text-[var(--dim)]">
            {channel.title || "Canal sem nome"}
          </p>
        </div>
        {list.length > 0 && (
          <span className="shrink-0 pb-0.5 text-sm font-bold text-[var(--dim)]">{countLabel}</span>
        )}
      </div>

      {list.length === 0 ? (
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
            <CalendarClock size={22} />
          </span>
          <p className="mt-3 font-extrabold text-[var(--text)]">Nenhum agendamento</p>
          <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            Agende um post pela janela do + e ele aparece aqui.
          </p>
          <button
            type="button"
            onClick={onNewPost}
            className="mt-4 flex min-h-[52px] items-center gap-2 rounded-full bg-[var(--accent)] px-5 font-extrabold text-[var(--on-accent)] active:scale-[0.98]"
          >
            <Plus size={19} />
            Novo post
          </button>
        </div>
      ) : (
        list.map((schedule) => {
          const paused = schedule.status === "paused";
          const busy = busyId === schedule.id;
          const media =
            schedule.mediaName || schedule.mediaType
              ? mediaInfo(schedule.mediaType)
              : null;
          return (
            <div
              key={schedule.id}
              className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm"
            >
              <button
                type="button"
                onClick={() => setPreviewing(schedule)}
                aria-label="Ver preview do post agendado"
                className={`flex w-full items-start gap-3 text-left active:scale-[0.99] ${
                  paused ? "opacity-60" : ""
                }`}
              >
                {isVisualMedia(schedule.mediaType) ? (
                  schedule.mediaType === "video" ||
                  schedule.mediaType === "animation" ||
                  schedule.mediaType === "gif" ? (
                    <video
                      src={scheduleMediaUrl(schedule.id)}
                      preload="metadata"
                      muted
                      playsInline
                      aria-hidden
                      className="h-11 w-11 shrink-0 rounded-[14px] bg-black object-cover"
                    />
                  ) : (
                    <img
                      src={scheduleMediaUrl(schedule.id)}
                      alt=""
                      loading="lazy"
                      className="h-11 w-11 shrink-0 rounded-[14px] object-cover"
                    />
                  )
                ) : (
                  <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
                    <CalendarClock size={21} aria-hidden />
                  </span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="flex items-start gap-2">
                    {/* Sem `block`: ele anulava o display do line-clamp. */}
                    <span className="min-w-0 flex-1 line-clamp-2 font-extrabold leading-snug text-[var(--text)]">
                      {scheduleTitle(schedule, channel)}
                    </span>
                    <span
                      className={`shrink-0 rounded-full px-2.5 py-1 text-xs font-extrabold ${
                        paused
                          ? "bg-[var(--warning-bg)] text-[var(--warning-text)]"
                          : "bg-[var(--success-bg)] text-[var(--success-text)]"
                      }`}
                    >
                      {paused ? "Pausado" : "Pendente"}
                    </span>
                  </span>
                  <span className="mt-1.5 flex flex-wrap items-center gap-1.5">
                    <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--accent)]">
                      {scheduleTypeLabel(schedule.scheduleType)}
                    </span>
                    <span className="text-sm font-extrabold text-[var(--dim)]">
                      {formatNextRun(schedule)}
                    </span>
                  </span>
                  {media && scheduleTitle(schedule, channel) !== media.label && (
                    <span className="mt-1.5 flex items-center gap-1.5 text-sm font-bold text-[var(--dim)]">
                      <span aria-hidden>{media.icon}</span>
                      <span className="min-w-0 truncate">
                        {isVisualMedia(schedule.mediaType)
                          ? media.label
                          : cleanMediaName(schedule.mediaName, media.label)}
                      </span>
                    </span>
                  )}
                </span>
              </button>

              <div className="mt-3.5 grid grid-cols-3 gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setEditing(schedule)}
                  className="flex min-h-[48px] items-center justify-center gap-1.5 rounded-full bg-[var(--surface-soft)] text-sm font-extrabold text-[var(--text)] active:scale-95 disabled:opacity-50"
                >
                  <Pencil size={15} />
                  Editar
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void toggleStatus(schedule)}
                  className="flex min-h-[48px] items-center justify-center gap-1.5 rounded-full bg-[var(--surface-soft)] text-sm font-extrabold text-[var(--text)] active:scale-95 disabled:opacity-50"
                >
                  {busy ? (
                    <Loader2 size={15} className="animate-spin" />
                  ) : paused ? (
                    <Play size={15} />
                  ) : (
                    <Pause size={15} />
                  )}
                  {paused ? "Retomar" : "Pausar"}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setConfirmDelete(schedule)}
                  className="flex min-h-[48px] items-center justify-center gap-1.5 rounded-full bg-[var(--error-bg)] text-sm font-extrabold text-[var(--error-text)] active:scale-95 disabled:opacity-50"
                >
                  <Trash2 size={15} />
                  Excluir
                </button>
              </div>
            </div>
          );
        })
      )}

      {/* Preview somente leitura do post completo (parseado do
          postData do DTO), em janela compacta — sem 80% vazia. */}
      {previewing &&
        (() => {
          const post = parseSchedulePost(previewing);
          const media = previewMediaOf(previewing, post.mediaType, post.mediaName);
          return (
            <BottomSheet
              compact
              ariaLabel="Preview do agendamento"
              title="Post agendado"
              subtitle={`${scheduleTypeLabel(previewing.scheduleType)} · ${formatNextRun(previewing)} · ${
                previewing.status === "paused" ? "Pausado" : "Pendente"
              }`}
              onClose={() => setPreviewing(null)}
              footer={
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    disabled={busyId === previewing.id}
                    onClick={async () => {
                      const next =
                        previewing.status === "paused" ? "pending" : "paused";
                      await toggleStatus(previewing);
                      setPreviewing({ ...previewing, status: next });
                    }}
                    className="flex min-h-[52px] items-center justify-center gap-1.5 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] active:scale-[0.98] disabled:opacity-50"
                  >
                    {busyId === previewing.id ? (
                      <Loader2 size={18} className="animate-spin" />
                    ) : previewing.status === "paused" ? (
                      <Play size={18} />
                    ) : (
                      <Pause size={18} />
                    )}
                    {previewing.status === "paused" ? "Retomar" : "Pausar"}
                  </button>
                  <button
                    type="button"
                    disabled={busyId === previewing.id}
                    onClick={() => {
                      setEditing(previewing);
                      setPreviewing(null);
                    }}
                    className="flex min-h-[52px] items-center justify-center gap-1.5 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.98] disabled:opacity-50"
                  >
                    <Pencil size={18} />
                    Editar
                  </button>
                </div>
              }
            >
              <TelegramPreview
                channel={channel}
                text={post.text}
                caption={
                  post.useChannelCaption ? (channel.defaultCaption?.caption ?? "") : ""
                }
                media={media}
                buttonRows={[
                  ...(post.useChannelButtons ? channelButtonRows(channel) : []),
                  ...buttonRowsOf(post.buttons),
                ]}
                reactions={post.reactions}
                timeLabel={
                  previewing.nextRunAt
                    ? toTimeInputValue(new Date(previewing.nextRunAt))
                    : undefined
                }
                dateLabel={(() => {
                  if (!previewing.nextRunAt) return "Hoje";
                  const when = new Date(previewing.nextRunAt);
                  const today = new Date();
                  const tomorrow = new Date(today);
                  tomorrow.setDate(today.getDate() + 1);
                  const sameDay = (a: Date, b: Date) =>
                    a.getFullYear() === b.getFullYear() &&
                    a.getMonth() === b.getMonth() &&
                    a.getDate() === b.getDate();
                  if (sameDay(when, today)) return "Hoje";
                  if (sameDay(when, tomorrow)) return "Amanhã";
                  return when.toLocaleDateString("pt-BR", {
                    day: "2-digit",
                    month: "2-digit",
                  });
                })()}
              />
              {previewing.status === "paused" && (
                <p className="mt-3 text-center text-sm font-bold text-[var(--dim)]">
                  Pausado — este post não será enviado até você retomar.
                </p>
              )}
            </BottomSheet>
          );
        })()}

      {editing && (
        <EditScheduleSheet
          schedule={editing}
          onClose={() => setEditing(null)}
          onSaved={async () => {
            setEditing(null);
            await onChanged();
          }}
        />
      )}

      {confirmDelete && (
        <div
          role="alertdialog"
          aria-modal="true"
          aria-label="Confirmar exclusão do agendamento"
          className="fixed inset-0 z-50 flex items-end justify-center bg-black/50 p-4 sm:items-center"
          onClick={() => !busyId && setConfirmDelete(null)}
        >
          <div
            className="w-full max-w-[400px] rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <p className="font-black text-[var(--text)]">Excluir este agendamento?</p>
            <p className="mt-1 line-clamp-2 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              {confirmDelete.previewText?.trim() || "Post agendado"} ·{" "}
              {formatNextRun(confirmDelete)}
            </p>
            <div className="mt-5 grid grid-cols-2 gap-2">
              <button
                type="button"
                disabled={Boolean(busyId)}
                onClick={() => setConfirmDelete(null)}
                className="min-h-[52px] rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
              >
                Cancelar
              </button>
              <button
                type="button"
                disabled={Boolean(busyId)}
                onClick={() => void remove(confirmDelete)}
                className="flex min-h-[52px] items-center justify-center gap-2 rounded-full bg-[var(--error-text)] font-extrabold text-white disabled:opacity-50"
              >
                {busyId ? <Loader2 size={17} className="animate-spin" /> : null}
                Excluir
              </button>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}

/* Editar agendamento: janela compacta (BottomSheet compact),
 * 5 tipos em segmented, data/hora, intervalo + janela início/fim.
 * Data passada: caixa vermelha sem texto de erro e Salvar bloqueado. */
function EditScheduleSheet({
  schedule,
  onClose,
  onSaved,
}: {
  schedule: ScheduleDTO;
  onClose: () => void;
  onSaved: () => Promise<void> | void;
}) {
  const next = schedule.nextRunAt ? new Date(schedule.nextRunAt) : new Date();
  const [type, setType] = useState<ScheduleType>(
    (["once", "daily", "weekly", "interval", "queue"].includes(schedule.scheduleType)
      ? schedule.scheduleType
      : "once") as ScheduleType,
  );
  const [date, setDate] = useState(toDateInputValue(next));
  const [time, setTime] = useState(
    schedule.scheduleTime?.slice(0, 5) || toTimeInputValue(next),
  );
  const [weekday, setWeekday] = useState(scheduleWeekday(schedule));
  const [intervalMin, setIntervalMin] = useState(String(schedule.intervalMin || 60));
  const [windowStart, setWindowStart] = useState(schedule.windowStart?.slice(0, 5) || "08:00");
  const [windowEnd, setWindowEnd] = useState(schedule.windowEnd?.slice(0, 5) || "22:00");
  const [saving, setSaving] = useState(false);

  const when = parseDateTime(date, time);
  const intervalValue = Number(intervalMin);
  const invalid =
    type === "once" || type === "queue"
      ? !when || when.getTime() <= Date.now()
      : type === "interval"
        ? !Number.isFinite(intervalValue) ||
          intervalValue < 1 ||
          !windowStart ||
          !windowEnd ||
          windowStart >= windowEnd
        : !time;

  const save = async () => {
    if (invalid || saving) return;
    const patch: SchedulePatch = { scheduleType: type };
    if (type === "once" && when) {
      patch.scheduledAt = when.toISOString();
      patch.nextRunAt = when.toISOString();
    } else if (type === "queue" && when) {
      patch.nextRunAt = when.toISOString();
    } else if (type === "daily") {
      patch.scheduleTime = time;
    } else if (type === "weekly") {
      patch.scheduleTime = time;
      patch.weekday = weekday;
      patch.scheduleDays = [weekday];
    } else if (type === "interval") {
      patch.intervalMin = Math.round(intervalValue);
      patch.windowStart = windowStart;
      patch.windowEnd = windowEnd;
    }
    setSaving(true);
    try {
      await patchSchedule(schedule.id, patch);
      toast.success("Agendamento atualizado");
      await onSaved();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao editar o agendamento.");
    } finally {
      setSaving(false);
    }
  };

  const types: { id: ScheduleType; label: string }[] = [
    { id: "once", label: "Único" },
    { id: "daily", label: "Diário" },
    { id: "weekly", label: "Semanal" },
    { id: "interval", label: "Intervalo" },
    { id: "queue", label: "Fila" },
  ];

  const inputClass = (red: boolean) =>
    `min-h-[52px] w-full rounded-[16px] bg-[var(--surface-soft)] px-4 font-bold text-[var(--text)] outline-none ${
      red
        ? "ring-2 ring-[var(--error-accent)] focus:ring-2 focus:ring-[var(--error-accent)]"
        : "focus:ring-2 focus:ring-[var(--accent)]"
    }`;
  const labelClass = "mb-2 block text-sm font-extrabold text-[var(--dim)]";

  // Resumo legível da escolha atual, igual ao texto do card.
  const summary = formatNextRun({
    ...schedule,
    scheduleType: type,
    scheduleTime: time,
    weekday,
    scheduleDays: [weekday],
    intervalMin: Number.isFinite(intervalValue) ? Math.round(intervalValue) : 0,
    windowStart,
    windowEnd,
    nextRunAt: when ? when.toISOString() : schedule.nextRunAt,
  });

  return (
    <BottomSheet
      compact
      ariaLabel="Editar agendamento"
      title="Editar agendamento"
      subtitle={(() => {
        const excerpt = schedule.previewText?.trim() || "Post agendado";
        const chars = Array.from(excerpt);
        return chars.length > 40 ? `${chars.slice(0, 40).join("")}…` : excerpt;
      })()}
      onClose={onClose}
      footer={
        <div className="grid grid-cols-2 gap-2.5">
          <button
            type="button"
            disabled={saving}
            onClick={onClose}
            className="min-h-[56px] rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
          >
            Cancelar
          </button>
          <button
            type="button"
            disabled={saving || invalid}
            onClick={() => void save()}
            className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-50"
          >
            {saving && <Loader2 size={18} className="animate-spin" />}
            {saving ? "Salvando…" : "Salvar"}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        {/* Segmented em grade limpa: 3 em cima, 2 embaixo. */}
        <div
          className="grid grid-cols-6 gap-1.5 rounded-[24px] bg-[var(--surface-soft)] p-1.5"
          role="radiogroup"
          aria-label="Tipo de agendamento"
        >
          {types.map((item, index) => (
            <button
              key={item.id}
              type="button"
              role="radio"
              aria-checked={type === item.id}
              onClick={() => setType(item.id)}
              className={`${index < 3 ? "col-span-2" : "col-span-3"} min-h-[44px] rounded-full font-extrabold active:scale-[0.98] ${
                type === item.id
                  ? "bg-[var(--accent)] text-[var(--on-accent)] shadow-sm"
                  : "text-[var(--dim)]"
              }`}
            >
              {item.label}
            </button>
          ))}
        </div>

        {type === "weekly" && (
          <div className="grid grid-cols-7 gap-1.5" role="radiogroup" aria-label="Dia da semana">
            {WEEKDAY_SHORT.map((label, day) => (
              <button
                key={label}
                type="button"
                role="radio"
                aria-checked={weekday === day}
                onClick={() => setWeekday(day)}
                className={`min-h-[48px] rounded-full text-sm font-extrabold active:scale-95 ${
                  weekday === day
                    ? "bg-[var(--accent)] text-[var(--on-accent)]"
                    : "bg-[var(--surface-soft)] text-[var(--text)]"
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        )}

        {(type === "once" || type === "queue") && (
          <>
            {type === "queue" &&
              typeof schedule.queuePosition === "number" &&
              schedule.queuePosition > 0 && (
                <p className="rounded-[16px] bg-[var(--surface-soft)] px-4 py-3.5 font-extrabold text-[var(--text)]">
                  {schedule.queuePosition}º da fila
                </p>
              )}
            <div className="grid grid-cols-2 gap-2.5">
              <label className="block">
                <span className={labelClass}>Data</span>
                <input
                  type="date"
                  value={date}
                  aria-label="Data do agendamento"
                  aria-invalid={invalid || undefined}
                  onChange={(e) => setDate(e.target.value)}
                  className={inputClass(invalid)}
                />
              </label>
              <label className="block">
                <span className={labelClass}>Hora</span>
                <input
                  type="time"
                  value={time}
                  aria-label="Hora do agendamento"
                  aria-invalid={invalid || undefined}
                  onChange={(e) => setTime(e.target.value)}
                  className={inputClass(invalid)}
                />
              </label>
            </div>
          </>
        )}

        {(type === "daily" || type === "weekly") && (
          <label className="block">
            <span className={labelClass}>Hora</span>
            <input
              type="time"
              value={time}
              aria-label="Hora do agendamento"
              aria-invalid={invalid || undefined}
              onChange={(e) => setTime(e.target.value)}
              className={inputClass(invalid)}
            />
          </label>
        )}

        {type === "interval" && (
          <>
            <label className="block">
              <span className={labelClass}>Intervalo (minutos)</span>
              <input
                type="number"
                inputMode="numeric"
                min={1}
                value={intervalMin}
                aria-label="Intervalo em minutos"
                aria-invalid={
                  (!Number.isFinite(intervalValue) || intervalValue < 1) || undefined
                }
                onChange={(e) => setIntervalMin(e.target.value)}
                className={inputClass(!Number.isFinite(intervalValue) || intervalValue < 1)}
              />
            </label>
            <div className="grid grid-cols-2 gap-2.5">
              <label className="block">
                <span className={labelClass}>Janela — início</span>
                <input
                  type="time"
                  value={windowStart}
                  aria-label="Início da janela"
                  aria-invalid={invalid || undefined}
                  onChange={(e) => setWindowStart(e.target.value)}
                  className={inputClass(invalid)}
                />
              </label>
              <label className="block">
                <span className={labelClass}>Janela — fim</span>
                <input
                  type="time"
                  value={windowEnd}
                  aria-label="Fim da janela"
                  aria-invalid={invalid || undefined}
                  onChange={(e) => setWindowEnd(e.target.value)}
                  className={inputClass(invalid)}
                />
              </label>
            </div>
          </>
        )}

        <p className="text-sm font-extrabold text-[var(--dim)]">{summary}</p>
      </div>
    </BottomSheet>
  );
}
