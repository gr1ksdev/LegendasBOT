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
  patchSchedule,
  updateScheduleStatus,
  type ScheduleDTO,
  type SchedulePatch,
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
import { TelegramPreview } from "./TelegramPreview";
import { toast } from "./Toast";

/* Tela Agendamentos do canal (sem aba no footer: entrada pelo card
 * "Próximo agendamento" do overview, rota /dashboard/:id/agendamentos,
 * footer visível com Início marcado). Lista com selo de tipo,
 * próximo envio legível e Pendente/Pausado; toque no card abre o
 * preview Telegram somente leitura; Editar/Pausar-Retomar/Excluir
 * com confirmação na exclusão. */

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

      <div className="mb-2">
        <h2 className="text-lg font-black text-[var(--text)]">Agendamentos</h2>
        <p className="mt-1 truncate text-sm font-semibold text-[var(--dim)]">
          {channel.title || "Canal sem nome"}
        </p>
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
            Agendar um post
          </button>
        </div>
      ) : (
        list.map((schedule) => {
          const paused = schedule.status === "paused";
          const busy = busyId === schedule.id;
          return (
            <div
              key={schedule.id}
              className={`rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm ${
                paused ? "opacity-60" : ""
              }`}
            >
              <button
                type="button"
                onClick={() => setPreviewing(schedule)}
                aria-label="Ver preview do post agendado"
                className="block w-full text-left active:scale-[0.99]"
              >
                <span className="flex flex-wrap items-center gap-1.5">
                  <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--accent)]">
                    {scheduleTypeLabel(schedule.scheduleType)}
                  </span>
                  <span
                    className={`rounded-full px-2.5 py-1 text-xs font-extrabold ${
                      paused
                        ? "bg-[var(--warning-bg)] text-[var(--warning-text)]"
                        : "bg-[var(--success-bg)] text-[var(--success-text)]"
                    }`}
                  >
                    {paused ? "Pausado" : "Pendente"}
                  </span>
                </span>
                <span className="mt-2.5 line-clamp-2 block font-semibold leading-relaxed text-[var(--text)]">
                  {schedule.previewText?.trim() || "Post agendado"}
                </span>
                <span className="mt-1.5 flex items-center gap-1.5 text-sm font-bold text-[var(--dim)]">
                  <CalendarClock size={15} aria-hidden />
                  {formatNextRun(schedule)}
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

      {/* Preview somente leitura: DTO traz o trecho (previewText),
          sem post completo — bolha simples com trecho + canal. */}
      {previewing && (
        <BottomSheet
          ariaLabel="Preview do agendamento"
          title="Agendamento"
          subtitle={`${scheduleTypeLabel(previewing.scheduleType)} · ${formatNextRun(previewing)}`}
          onClose={() => setPreviewing(null)}
          footer={
            <button
              type="button"
              onClick={() => setPreviewing(null)}
              className="flex min-h-[56px] w-full items-center justify-center rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99]"
            >
              Fechar
            </button>
          }
        >
          <TelegramPreview
            channel={channel}
            text={previewing.previewText?.trim() || "Post agendado"}
            timeLabel={
              previewing.nextRunAt
                ? toTimeInputValue(new Date(previewing.nextRunAt))
                : undefined
            }
          />
        </BottomSheet>
      )}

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

/* Editar agendamento: janela 80% redimensionável (BottomSheet),
 * 5 tipos, data/hora, intervalo em minutos + janela início/fim.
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
    `min-h-[56px] w-full rounded-[16px] bg-[var(--surface-soft)] px-4 font-bold text-[var(--text)] outline-none ${
      red
        ? "ring-2 ring-[var(--error-accent)] focus:ring-2 focus:ring-[var(--error-accent)]"
        : "focus:ring-2 focus:ring-[var(--accent)]"
    }`;
  const labelClass =
    "mb-2 block text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]";

  return (
    <BottomSheet
      ariaLabel="Editar agendamento"
      title="Editar agendamento"
      subtitle={schedule.previewText?.trim() || "Post agendado"}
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
      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="Tipo de agendamento">
          {types.map((item) => (
            <button
              key={item.id}
              type="button"
              role="radio"
              aria-checked={type === item.id}
              onClick={() => setType(item.id)}
              className={`min-h-[48px] rounded-full px-4 font-extrabold active:scale-[0.98] ${
                type === item.id
                  ? "bg-[var(--accent)] text-[var(--on-accent)]"
                  : "bg-[var(--surface-soft)] text-[var(--text)]"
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
      </div>
    </BottomSheet>
  );
}
