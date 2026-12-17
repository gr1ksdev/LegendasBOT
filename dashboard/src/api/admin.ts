import { ApiError, apiFetch, csrfToken, fetchWithTimeout, invalidateApiCache } from "./client";
import type {
  AdminOverview,
  AuditResult,
  BulkDeleteResult,
  ChannelEventListResult,
  LogsDeleted,
  NoticeRequest,
  ServerConfig,
  UpdateConfigRequest,
} from "../types.generated";

/* Cliente do Painel Admin. Endpoints existentes vêm do OpenAPI
 * (tipos gerados); monitoramento/alertas/backup e o broadcast com
 * anexo + exclusão automática são o contrato novo do porte — tipos
 * locais até o backend gerar os tipos (check:types). */

export type AdminRole = "admin" | "owner";

export interface NoticePayload extends NoticeRequest {
  /** Exclusão automática da postagem, em minutos (0/ausente = não). */
  deleteAfterMinutes?: number;
}

export interface NoticeResult {
  enqueued: number;
  duplicate?: boolean;
}

export interface MonitoringSummary {
  postsToday: number;
  errorsToday: number;
  activeChannelsToday: number;
  queuePending: number;
  deadLettersBroadcast: number;
  deadLettersChannelPost: number;
}

export interface AdminAlerts {
  enabledErrosSeguidos: boolean;
  enabledBotRemovido: boolean;
  enabledDeadLetter: boolean;
  enabledCanalParado: boolean;
  enabledBroadcastFalhas: boolean;
  limiarErros: number;
  limiarMinutos: number;
  silencioMinutos: number;
  resumoDiario: boolean;
  resumoHorario: string;
}

export interface BackupStatus {
  lastBackupAt?: string | null;
  lastSizeBytes?: number | null;
}

export interface BackupResult {
  sizeBytes: number;
  url?: string;
  filename?: string;
  createdAt?: string;
}

export type DeadLetterQueue = "broadcast" | "channelpost";

export interface DeadLetterList {
  queue: string;
  total: number;
  items: unknown[];
}

export interface LogsFilters {
  q?: string;
  channelId?: number;
  ownerId?: number;
  actorId?: number;
  source?: string;
  status?: string;
  dateFrom?: string;
  dateTo?: string;
  limit?: number;
  offset?: number;
}

interface Envelope<T> {
  success: boolean;
  message?: string;
  data?: T;
}

async function unwrap<T>(promise: Promise<Envelope<T> | null>, fallback: string): Promise<T> {
  const body = await promise;
  if (!body || body.data === undefined || body.data === null) {
    throw new ApiError(body?.message || fallback, 0);
  }
  return body.data;
}

export function fetchAdminOverview(signal?: AbortSignal): Promise<AdminOverview> {
  return unwrap(apiFetch("/api/admin/overview", { signal }), "Erro ao carregar o painel");
}

export function toggleUserAdmin(userId: number): Promise<{ isAdmin: boolean }> {
  return unwrap(
    apiFetch(`/api/admin/users/${userId}/admin`, { method: "POST" }),
    "Erro ao alterar o admin",
  );
}

export function toggleUserBlacklist(userId: number): Promise<{ isBlacklisted: boolean }> {
  return unwrap(
    apiFetch(`/api/admin/users/${userId}/blacklist`, { method: "POST" }),
    "Erro ao alterar a blacklist",
  );
}

/** Broadcast: sem anexo vai JSON; com anexo, multipart payload+media
 * (mesmo esquema da janela do "+"), sempre com Idempotency-Key. */
export async function sendAdminNotice(
  payload: NoticePayload,
  media: File | null,
  idempotencyKey: string,
): Promise<NoticeResult> {
  if (!media) {
    return unwrap(
      apiFetch("/api/admin/notice", {
        method: "POST",
        headers: { "Idempotency-Key": idempotencyKey },
        body: JSON.stringify(payload),
      }),
      "Erro ao enviar o broadcast",
    );
  }
  const form = new FormData();
  form.append("payload", JSON.stringify(payload));
  form.append("media", media, media.name);
  const response = await fetchWithTimeout("/api/admin/notice", {
    method: "POST",
    credentials: "include",
    headers: { "X-CSRF-Token": csrfToken(), "Idempotency-Key": idempotencyKey },
    body: form,
    timeoutMs: 120_000,
  }).finally(invalidateApiCache);
  const body = (await response.json().catch(() => null)) as Envelope<NoticeResult> | null;
  if (!response.ok || !body?.success || !body.data) {
    throw new ApiError(body?.message || `Erro ao enviar o broadcast (${response.status})`, response.status);
  }
  return body.data;
}

export interface AuditScan {
  results: AuditResult[];
  /** Canais inconclusivos (header X-Audit-Unknown-Count). */
  unknownCount: number;
}

/** Varredura checkbot: fetch direto porque o apiFetch não expõe
 * os headers (inconclusivos vêm no X-Audit-Unknown-Count). */
export async function fetchAuditCheckbot(signal?: AbortSignal): Promise<AuditScan> {
  const response = await fetchWithTimeout("/api/admin/audit/checkbot", {
    credentials: "include",
    signal,
    timeoutMs: 120_000,
  });
  const body = (await response.json().catch(() => null)) as Envelope<AuditResult[]> | null;
  if (!response.ok || !body?.success) {
    throw new ApiError(body?.message || `Erro na varredura (${response.status})`, response.status);
  }
  const unknown = Number(response.headers.get("X-Audit-Unknown-Count") || 0);
  return { results: body.data || [], unknownCount: Number.isFinite(unknown) ? unknown : 0 };
}

export function bulkDeleteChannels(userId: number, channelIds: number[]): Promise<BulkDeleteResult> {
  return unwrap(
    apiFetch("/api/admin/audit/bulk-delete", {
      method: "POST",
      body: JSON.stringify({ userId, channelIds }),
    }),
    "Erro ao limpar os canais",
  );
}

export function fetchAdminLogs(filters: LogsFilters, signal?: AbortSignal): Promise<ChannelEventListResult> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (value !== undefined && value !== null && String(value).trim() !== "") {
      params.set(key, String(value));
    }
  }
  const qs = params.toString();
  return unwrap(
    apiFetch(`/api/admin/logs${qs ? `?${qs}` : ""}`, { signal }),
    "Erro ao carregar os logs",
  );
}

export function deleteAllAdminLogs(): Promise<LogsDeleted> {
  return unwrap(apiFetch("/api/admin/logs", { method: "DELETE" }), "Erro ao excluir os logs");
}

export function fetchAdminConfig(): Promise<ServerConfig> {
  return unwrap(apiFetch("/api/admin/config"), "Erro ao carregar as configurações");
}

export function updateAdminConfig(payload: UpdateConfigRequest): Promise<ServerConfig> {
  return unwrap(
    apiFetch("/api/admin/config", { method: "PUT", body: JSON.stringify(payload) }),
    "Erro ao salvar as configurações",
  );
}

export function fetchDeadLetters(
  queue: DeadLetterQueue,
  limit = 50,
  signal?: AbortSignal,
): Promise<DeadLetterList> {
  return unwrap(
    apiFetch(`/api/admin/dead-letters?queue=${queue}&limit=${limit}`, { signal }),
    "Erro ao carregar as dead-letters",
  );
}

export function clearDeadLetters(queue: DeadLetterQueue): Promise<{ queue: string; cleared: number }> {
  return unwrap(
    apiFetch(`/api/admin/dead-letters?queue=${queue}`, { method: "DELETE" }),
    "Erro ao limpar a fila",
  );
}

export function replayDeadLetters(
  queue: DeadLetterQueue,
  limit = 1000,
): Promise<{ queue: string; replayed: number }> {
  return unwrap(
    apiFetch("/api/admin/dead-letters/replay", {
      method: "POST",
      body: JSON.stringify({ queue, limit }),
    }),
    "Erro ao reenviar os itens",
  );
}

export function fetchMonitoringSummary(signal?: AbortSignal): Promise<MonitoringSummary> {
  return unwrap(
    apiFetch("/api/admin/monitoring/summary", { signal }),
    "Erro ao carregar o monitoramento",
  );
}

export function fetchAdminAlerts(): Promise<AdminAlerts> {
  return unwrap(apiFetch("/api/admin/alerts"), "Erro ao carregar os alertas");
}

export function updateAdminAlerts(payload: AdminAlerts): Promise<AdminAlerts> {
  return unwrap(
    apiFetch("/api/admin/alerts", { method: "PUT", body: JSON.stringify(payload) }),
    "Erro ao salvar os alertas",
  );
}

export function fetchBackupStatus(): Promise<BackupStatus> {
  return unwrap(apiFetch("/api/admin/backup/status"), "Erro ao carregar o backup");
}

/** Gera o backup essencial: com R2 responde JSON {sizeBytes,url};
 * sem R2 devolve o arquivo como download (headers X-Backup-*) —
 * aqui vira object URL para o clique de download da tela. */
export async function generateBackup(): Promise<BackupResult> {
  const response = await fetchWithTimeout("/api/admin/backup", {
    method: "POST",
    credentials: "include",
    headers: { "X-CSRF-Token": csrfToken() },
    timeoutMs: 120_000,
  }).finally(invalidateApiCache);
  const sizeHeader = response.headers.get("X-Backup-Size-Bytes");
  if (response.ok && sizeHeader) {
    const blob = await response.blob();
    return {
      sizeBytes: Number(sizeHeader) || blob.size,
      url: URL.createObjectURL(blob),
      filename: response.headers.get("X-Backup-Filename") || "backup-legendasbot.json",
      createdAt: response.headers.get("X-Backup-Created-At") || undefined,
    };
  }
  const body = (await response.json().catch(() => null)) as Envelope<BackupResult> | null;
  if (!response.ok || !body?.success || !body.data) {
    throw new ApiError(body?.message || `Erro ao gerar o backup (${response.status})`, response.status);
  }
  return body.data;
}
