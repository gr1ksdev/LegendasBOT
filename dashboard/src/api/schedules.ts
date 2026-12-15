import { apiFetch } from "./client";

/* Agendamentos do usuário (tela Agendamentos + overview).
 * GET /api/schedule lista tudo do usuário (filtrar channelId no
 * cliente); PUT /api/schedule/:id/status pausa/retoma;
 * PATCH /api/schedule/:id edita tipo/data/hora/intervalo;
 * DELETE /api/schedule/:id exclui.
 * Tipos locais: types.generated.ts ainda não traz previewText nem
 * os campos novos — não editar o gerado (o pai regenera). */

export type ScheduleType = "once" | "daily" | "weekly" | "interval" | "queue";
export type ScheduleStatus = "pending" | "paused" | "processing" | "sent" | "cancelled" | "failed";

export interface ScheduleDTO {
  id: string;
  channelId: number;
  channelTitle?: string;
  scheduleType: ScheduleType | string;
  scheduleTime?: string;
  scheduledAt?: string | null;
  /** JSON em string ('[1,3,5]') ou já como array, conforme o DTO. */
  scheduleDays?: string | number[];
  /** 0 = domingo … 6 = sábado (mesma convenção do Date.getDay). */
  weekday?: number;
  nextRunAt: string;
  status: ScheduleStatus | string;
  /** Trecho do post para a lista/preview somente leitura. */
  previewText?: string;
  intervalMin?: number;
  windowStart?: string;
  windowEnd?: string;
  queuePosition?: number;
  queueGroupId?: string;
}

export interface SchedulePatch {
  scheduleType?: ScheduleType;
  scheduledAt?: string;
  nextRunAt?: string;
  scheduleTime?: string;
  weekday?: number;
  scheduleDays?: number[];
  intervalMin?: number;
  windowStart?: string;
  windowEnd?: string;
}

interface SchedulesResponse {
  success: boolean;
  message?: string;
  data?: ScheduleDTO[] | null;
}

interface ScheduleResponse {
  success: boolean;
  message?: string;
  data?: ScheduleDTO | null;
}

function ensureSuccess(res: { success: boolean; message?: string } | null, fallback: string) {
  if (res && res.success === false) throw new Error(res.message || fallback);
}

/** Todos os agendamentos do usuário (GET /api/schedule). */
export async function fetchSchedules(): Promise<ScheduleDTO[]> {
  const res = (await apiFetch("/api/schedule")) as SchedulesResponse;
  ensureSuccess(res, "Erro ao carregar agendamentos");
  return res.data ?? [];
}

/** Pausa ou retoma (PUT /api/schedule/:id/status). */
export async function updateScheduleStatus(
  id: string,
  status: "paused" | "pending",
): Promise<void> {
  const res = (await apiFetch(`/api/schedule/${encodeURIComponent(id)}/status`, {
    method: "PUT",
    body: JSON.stringify({ status }),
  })) as ScheduleResponse | null;
  ensureSuccess(res, "Erro ao atualizar o agendamento");
}

/** Edita tipo/data/hora/intervalo (PATCH /api/schedule/:id). */
export async function patchSchedule(id: string, patch: SchedulePatch): Promise<ScheduleDTO | null> {
  const res = (await apiFetch(`/api/schedule/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  })) as ScheduleResponse | null;
  ensureSuccess(res, "Erro ao editar o agendamento");
  return res?.data ?? null;
}

/** Exclui (DELETE /api/schedule/:id). */
export async function deleteSchedule(id: string): Promise<void> {
  const res = (await apiFetch(`/api/schedule/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })) as ScheduleResponse | null;
  ensureSuccess(res, "Erro ao excluir o agendamento");
}

/** Agendamentos ativos de um canal, pendentes primeiro por próximo envio. */
export function channelSchedules(schedules: ScheduleDTO[], channelId: number): ScheduleDTO[] {
  return schedules
    .filter(
      (s) =>
        s.channelId === channelId &&
        (s.status === "pending" || s.status === "paused" || s.status === "processing"),
    )
    .sort((a, b) => {
      const rank = (s: ScheduleDTO) => (s.status === "paused" ? 1 : 0);
      return rank(a) - rank(b) || (a.nextRunAt || "").localeCompare(b.nextRunAt || "");
    });
}

/** Próximo envio do canal: menor nextRunAt entre os pendentes. */
export function nextChannelSchedule(
  schedules: ScheduleDTO[],
  channelId: number,
): ScheduleDTO | undefined {
  return schedules
    .filter((s) => s.channelId === channelId && s.status === "pending" && s.nextRunAt)
    .sort((a, b) => a.nextRunAt.localeCompare(b.nextRunAt))[0];
}
