import { ApiError } from './client';
import type { PublishPost, PublishPostRequest } from '../types.generated';

/* Publicação direta no canal (janela do "+"):
 * POST /api/channel/:channelId/post em multipart — campo "payload"
 * com o JSON das escolhas e campo "media" opcional com um arquivo.
 * Não usa o apiFetch porque ele força Content-Type JSON; aqui o
 * navegador monta o boundary do multipart sozinho. CSRF double-
 * submit igual ao client (cookie csrf_token -> header). */

const csrfToken = (): string => {
    const match = document.cookie.match(/(?:^|; )csrf_token=([^;]*)/);
    return match ? decodeURIComponent(match[1]) : '';
};

interface PublishResponse {
    success: boolean;
    message?: string;
    data?: PublishPost;
}

export async function publishPost(
    channelId: number,
    payload: PublishPostRequest,
    media: File | null,
): Promise<PublishPost> {
    const form = new FormData();
    form.append('payload', JSON.stringify(payload));
    if (media) form.append('media', media, media.name);

    const response = await fetch(`/api/channel/${channelId}/post`, {
        method: 'POST',
        credentials: 'include',
        headers: { 'X-CSRF-Token': csrfToken() },
        body: form,
    });

    const body = (await response.json().catch(() => null)) as PublishResponse | null;
    if (!response.ok || !body?.success || !body.data) {
        throw new ApiError(
            body?.message || `Erro ao publicar (${response.status})`,
            response.status,
        );
    }
    return body.data;
}
