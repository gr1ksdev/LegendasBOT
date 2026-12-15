import type { ScheduleDTO } from "../api/schedules";

/* Textos legíveis de agendamento, compartilhados entre a janela do
 * "+", o overview e a tela Agendamentos. weekday segue o
 * Date.getDay: 0 = domingo … 6 = sábado. */

export const WEEKDAY_SHORT = ["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"];
export const WEEKDAY_FULL = [
  "domingo",
  "segunda",
  "terça",
  "quarta",
  "quinta",
  "sexta",
  "sábado",
];

export function scheduleTypeLabel(type: string): string {
  switch (type) {
    case "once":
      return "Único";
    case "daily":
      return "Diário";
    case "weekly":
      return "Semanal";
    case "interval":
      return "Intervalo";
    case "queue":
      return "Fila";
    default:
      return type;
  }
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

/** "2026-12-16" para input date, no fuso local. */
export function toDateInputValue(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** "19:00" para input time, no fuso local. */
export function toTimeInputValue(date: Date): string {
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function addDays(date: Date, days: number): Date {
  const next = new Date(date);
  next.setDate(next.getDate() + days);
  return next;
}

function sameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

function dayMonth(date: Date): string {
  return `${pad(date.getDate())}/${pad(date.getMonth() + 1)}`;
}

/** "Amanhã, 16/12 às 19:00" / "Hoje, 15/12 às 19:00" / "20/12 às 19:00". */
export function formatDateTimeReadable(date: Date, now = new Date()): string {
  const time = toTimeInputValue(date);
  if (sameDay(date, now)) return `Hoje, ${dayMonth(date)} às ${time}`;
  if (sameDay(date, addDays(now, 1))) return `Amanhã, ${dayMonth(date)} às ${time}`;
  return `${dayMonth(date)} às ${time}`;
}

/** Versão curta pro card do overview: "Amanhã 19:00" / "16/12 19:00". */
export function formatDateTimeShort(date: Date, now = new Date()): string {
  const time = toTimeInputValue(date);
  if (sameDay(date, now)) return `Hoje ${time}`;
  if (sameDay(date, addDays(now, 1))) return `Amanhã ${time}`;
  return `${dayMonth(date)} ${time}`;
}

export interface ScheduleChoice {
  type: "once" | "daily" | "weekly";
  /** YYYY-MM-DD (once). */
  date: string;
  /** HH:MM. */
  time: string;
  /** 0 = domingo … 6 = sábado (weekly). */
  weekday: number;
}

/** Resumo da escolha na janela do "+": "Todo dia às 09:00",
 * "Toda terça às 19:00", "Amanhã, 16/12 às 19:00". */
export function formatScheduleChoice(choice: ScheduleChoice, now = new Date()): string {
  if (choice.type === "daily") return `Todo dia às ${choice.time || "--:--"}`;
  if (choice.type === "weekly") {
    const name = WEEKDAY_FULL[choice.weekday] ?? "";
    const article = choice.weekday === 0 || choice.weekday === 6 ? "Todo" : "Toda";
    return `${article} ${name} às ${choice.time || "--:--"}`;
  }
  const when = parseDateTime(choice.date, choice.time);
  return when ? formatDateTimeReadable(when, now) : "Data e hora";
}

/** Junta date+time dos inputs nativos num Date local (null se incompleto). */
export function parseDateTime(date: string, time: string): Date | null {
  if (!date || !time) return null;
  const parsed = new Date(`${date}T${time}:00`);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

function parseScheduleDays(schedule: ScheduleDTO): number[] {
  const raw = schedule.scheduleDays;
  if (Array.isArray(raw)) return raw.filter((d) => typeof d === "number");
  if (typeof raw === "string" && raw.trim()) {
    try {
      const parsed = JSON.parse(raw) as unknown;
      if (Array.isArray(parsed)) return parsed.filter((d) => typeof d === "number");
    } catch {
      // scheduleDays fora do formato esperado: ignora.
    }
  }
  return [];
}

export function scheduleWeekday(schedule: ScheduleDTO): number {
  if (typeof schedule.weekday === "number") return schedule.weekday;
  const days = parseScheduleDays(schedule);
  if (days.length > 0) return days[0];
  const next = schedule.nextRunAt ? new Date(schedule.nextRunAt) : null;
  return next && !Number.isNaN(next.getTime()) ? next.getDay() : 0;
}

function scheduleTimeOf(schedule: ScheduleDTO): string {
  if (schedule.scheduleTime) return schedule.scheduleTime.slice(0, 5);
  const next = schedule.nextRunAt ? new Date(schedule.nextRunAt) : null;
  return next && !Number.isNaN(next.getTime()) ? toTimeInputValue(next) : "--:--";
}

/** Próximo envio legível para lista/overview. */
export function formatNextRun(schedule: ScheduleDTO, now = new Date()): string {
  const next = schedule.nextRunAt ? new Date(schedule.nextRunAt) : null;
  const nextValid = next && !Number.isNaN(next.getTime()) ? next : null;
  switch (schedule.scheduleType) {
    case "daily":
      return `Todo dia às ${scheduleTimeOf(schedule)}`;
    case "weekly": {
      const weekday = scheduleWeekday(schedule);
      const article = weekday === 0 || weekday === 6 ? "Todo" : "Toda";
      return `${article} ${WEEKDAY_FULL[weekday]} às ${scheduleTimeOf(schedule)}`;
    }
    case "interval": {
      const minutes = schedule.intervalMin ?? 0;
      const every =
        minutes === 1 ? "A cada 1 minuto" : `A cada ${minutes} minutos`;
      const window =
        schedule.windowStart && schedule.windowEnd
          ? ` · ${schedule.windowStart.slice(0, 5)}–${schedule.windowEnd.slice(0, 5)}`
          : "";
      return `${every}${window}`;
    }
    case "queue": {
      const position =
        typeof schedule.queuePosition === "number" && schedule.queuePosition > 0
          ? `${schedule.queuePosition}º da fila`
          : "Na fila";
      return nextValid ? `${position} · ${formatDateTimeReadable(nextValid, now)}` : position;
    }
    default:
      return nextValid ? formatDateTimeReadable(nextValid, now) : "Sem próximo envio";
  }
}
