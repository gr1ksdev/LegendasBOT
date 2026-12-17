import { apiFetch } from "./client";

/* Agendamentos do usuário (tela Agendamentos + overview).
 * GET /api/schedule lista tudo do usuário (filtrar channelId no
 * cliente); PUT /api/schedule/:id/status pausa/retoma;
 * PATCH /api/schedule/:id edita tipo/data/hora/intervalo;
 * DELETE /api/schedule/:id exclui.
 * Tipos locais enxutos (o gerado traz o DTO completo); os campos
 * de mídia/preview vêm do mesmo DTO. */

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
  /** JSON do post (snapshot dashboard_post ou PostBuilder antigo),
   * já exposto pelo DTO do dono; o preview completo parseia aqui. */
  postData?: string;
  /** Nome original do arquivo de mídia, quando houver. */
  mediaName?: string;
  /** Tipo da mídia (photo/video/document/...), quando houver. */
  mediaType?: string;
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
export async function fetchSchedules(signal?: AbortSignal): Promise<ScheduleDTO[]> {
  const res = (await apiFetch("/api/schedule", { signal })) as SchedulesResponse;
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

/** URL da mídia do agendamento (proxy autenticado do file_id). */
export function scheduleMediaUrl(id: string): string {
  return `/api/schedule/${encodeURIComponent(id)}/media`;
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

/* Preview completo do post agendado, parseado do postData que o
 * DTO já expõe ao dono (posse validada no backend): snapshot
 * dashboard_post da janela do "+" ou PostBuilderState antigo. */

export interface SchedulePostButton {
  name: string;
  url?: string;
  style?: string;
  /** Linha do teclado (0-based); ausente = linha própria. */
  row?: number;
}

export interface SchedulePostPreview {
  text: string;
  /** Legenda padrão do canal entra no envio (resolvida na hora). */
  useChannelCaption: boolean;
  /** Botões do canal entram no envio (resolvidos na hora). */
  useChannelButtons: boolean;
  /** Extras do snapshot ou botões do PostBuilder antigo. */
  buttons: SchedulePostButton[];
  reactions: string[];
  mediaName?: string;
  mediaType?: string;
}

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" ? (value as Record<string, unknown>) : {};
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function parseButtons(raw: unknown): SchedulePostButton[] {
  if (!Array.isArray(raw)) return [];
  const buttons: SchedulePostButton[] = [];
  for (const item of raw) {
    const button = asRecord(item);
    const name = asString(button.nameButton) || asString(button.text);
    if (!name.trim()) continue;
    buttons.push({
      name,
      url: asString(button.buttonUrl) || asString(button.url) || undefined,
      style: asString(button.style) || undefined,
      row: typeof button.row === "number" ? button.row : undefined,
    });
  }
  return buttons;
}

/** Post completo para o preview somente leitura da lista. */
export function parseSchedulePost(schedule: ScheduleDTO): SchedulePostPreview {
  const fallback: SchedulePostPreview = {
    text: schedule.previewText?.trim() || "",
    useChannelCaption: false,
    useChannelButtons: false,
    buttons: [],
    reactions: [],
    mediaName: schedule.mediaName || undefined,
    mediaType: schedule.mediaType || undefined,
  };
  if (!schedule.postData) return fallback;

  let raw: Record<string, unknown>;
  try {
    raw = asRecord(JSON.parse(schedule.postData) as unknown);
  } catch {
    return fallback;
  }

  const mediaName =
    schedule.mediaName || asString(raw.mediaName) || asString(raw.media_name) || undefined;
  const mediaType =
    schedule.mediaType || asString(raw.mediaType) || asString(raw.media_type) || undefined;

  // Snapshot da janela do "+": texto + extras + reações, com
  // legenda/botões do canal pelos flags useChannel*.
  if (raw.kind === "dashboard_post" || typeof raw.text === "string" || Array.isArray(raw.extraButtons)) {
    const combined = raw.useChannelCaptionButtons === true;
    return {
      text: asString(raw.text),
      useChannelCaption:
        typeof raw.useChannelCaption === "boolean" ? raw.useChannelCaption : combined,
      useChannelButtons:
        typeof raw.useChannelButtons === "boolean" ? raw.useChannelButtons : combined,
      buttons: parseButtons(raw.extraButtons),
      reactions:
        raw.reactionsEnabled === true && Array.isArray(raw.reactions)
          ? raw.reactions.filter((r): r is string => typeof r === "string" && r.trim() !== "")
          : [],
      mediaName,
      mediaType,
    };
  }

  // PostBuilder antigo: título/corpo/rodapé, botões já montados e
  // reações em string separada por vírgula.
  const text = [asString(raw.title), asString(raw.body), asString(raw.footer)]
    .map((part) => part.trim())
    .filter(Boolean)
    .join("\n");
  return {
    text: text || fallback.text,
    useChannelCaption: false,
    useChannelButtons: false,
    buttons: parseButtons(raw.buttons),
    reactions: asString(raw.reactions)
      .split(",")
      .map((r) => r.trim())
      .filter(Boolean),
    mediaName,
    mediaType,
  };
}
