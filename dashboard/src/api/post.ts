import { ApiError, csrfToken, fetchWithTimeout, invalidateApiCache } from './client';
import type { ScheduleDTO } from './schedules';
import type { ButtonCreateRequest, PublishPost, PublishPostRequest } from '../types.generated';

/* Publicação/agendamento/PostBuilder da janela do "+": multipart
 * com campo "payload" (JSON das escolhas) e campo "media" opcional
 * com um arquivo. Não usa o apiFetch porque ele força Content-Type
 * JSON; aqui o navegador monta o boundary do multipart sozinho.
 * CSRF double-submit igual ao client (cookie csrf_token -> header).
 *
 * Tipos locais estendidos: types.generated.ts ainda não traz `row`
 * nos botões extras nem `schedule` — não editar o gerado. */

export interface ExtraButtonPayload extends ButtonCreateRequest {
    /** Linha do botão extra no post (0-based); até 3 por linha. */
    row: number;
}

export interface SchedulePayload {
    type: 'once' | 'daily' | 'weekly';
    /** ISO do envio único (type once). */
    scheduledAt?: string;
    /** HH:MM (daily/weekly). */
    scheduleTime?: string;
    /** 0 = domingo … 6 = sábado (weekly). */
    weekday?: number;
}

export interface PostPayload extends Omit<PublishPostRequest, 'extraButtons'> {
    extraButtons?: ExtraButtonPayload[];
    schedule?: SchedulePayload;
}

export interface PostBuilderSession {
    sessionId: string;
    code: string;
}

async function postMultipart<T>(
    url: string,
    payload: PostPayload,
    media: File | null,
    fallback: string,
): Promise<T> {
    const form = new FormData();
    form.append('payload', JSON.stringify(payload));
    if (media) form.append('media', media, media.name);

    const response = await fetchWithTimeout(url, {
        method: 'POST',
        credentials: 'include',
        headers: { 'X-CSRF-Token': csrfToken() },
        body: form,
        // Upload de mídia + staging no Telegram pode demorar.
        timeoutMs: 120_000,
    }).finally(invalidateApiCache);

    const body = (await response.json().catch(() => null)) as {
        success: boolean;
        message?: string;
        data?: T;
    } | null;
    if (!response.ok || !body?.success || !body.data) {
        throw new ApiError(body?.message || `${fallback} (${response.status})`, response.status);
    }
    return body.data;
}

/** Publica agora (POST /api/channel/:channelId/post). */
export function publishPost(
    channelId: number,
    payload: PostPayload,
    media: File | null,
): Promise<PublishPost> {
    return postMultipart(`/api/channel/${channelId}/post`, payload, media, 'Erro ao publicar');
}

/** Salva a sessão PostBuilder e devolve o código para colar em
 * qualquer chat do Telegram (POST /api/channel/:channelId/post/postbuilder). */
export function createPostBuilderCode(
    channelId: number,
    payload: PostPayload,
    media: File | null,
): Promise<PostBuilderSession> {
    return postMultipart(
        `/api/channel/${channelId}/post/postbuilder`,
        payload,
        media,
        'Erro ao gerar o código',
    );
}

/** Agenda o post (POST /api/channel/:channelId/post/schedule);
 * o payload carrega o campo `schedule`. */
export function schedulePost(
    channelId: number,
    payload: PostPayload,
    media: File | null,
): Promise<ScheduleDTO> {
    return postMultipart(
        `/api/channel/${channelId}/post/schedule`,
        payload,
        media,
        'Erro ao agendar',
    );
}
