import { apiFetch } from './client';
import type {
    ChannelDTO,
    DynamicLinksRequest,
    UpdateButtonsPermissionRequest,
    UpdateMessagePermissionRequest,
    UserLookupDTO,
} from '../types.generated';

interface ChannelsResponse {
    success: boolean;
    message?: string;
    data?: ChannelDTO[] | null;
}

/** Canais do usuário autenticado (GET /api/me/channels). */
export const fetchMyChannels = async (): Promise<ChannelDTO[]> => {
    const res = (await apiFetch('/api/me/channels')) as ChannelsResponse;
    return res.data ?? [];
};

import type { ChannelWithOwner, ScheduledPost } from '../types.generated';

interface ChannelResponse {
    success: boolean;
    message?: string;
    data?: ChannelWithOwner;
}

/** Detalhe do canal selecionado (GET /api/channel/:channelId). */
export const fetchChannel = async (channelId: number): Promise<ChannelWithOwner> => {
    const res = (await apiFetch(`/api/channel/${channelId}`)) as ChannelResponse;
    if (!res.data) throw new Error(res.message || 'Canal não encontrado');
    return res.data;
};

/** Desconecta o canal (DELETE /api/channel/:channelId) — mesmo
 * endpoint que a dashboard antiga usava. */
export const disconnectChannel = async (channelId: number): Promise<void> => {
    await apiFetch(`/api/channel/${channelId}`, { method: 'DELETE' });
};

interface SchedulesResponse {
    success: boolean;
    message?: string;
    data?: ScheduledPost[] | null;
}

/** Agendamentos do usuário (GET /api/schedule). */
export const fetchMySchedules = async (): Promise<ScheduledPost[]> => {
    const res = (await apiFetch('/api/schedule')) as SchedulesResponse;
    return res.data ?? [];
};

interface SaveResponse {
    success: boolean;
    message?: string;
}

async function save(url: string, method: string, body: unknown, fallback: string): Promise<void> {
    const res = (await apiFetch(url, {
        method,
        body: JSON.stringify(body),
    })) as SaveResponse | null;
    if (res && res.success === false) throw new Error(res.message || fallback);
}

/** Permissões de legenda/reações por tipo
 * (PUT /api/channel/:channelId/caption/permissions, objeto inteiro). */
export const updateMessagePermission = (
    channelId: number,
    perms: UpdateMessagePermissionRequest,
): Promise<void> =>
    save(
        `/api/channel/${channelId}/caption/permissions`,
        'PUT',
        perms,
        'Erro ao atualizar permissão',
    );

/** Permissões de botões por tipo
 * (PUT /api/channel/:channelId/buttons/permissions, objeto inteiro). */
export const updateButtonsPermission = (
    channelId: number,
    perms: UpdateButtonsPermissionRequest,
): Promise<void> =>
    save(
        `/api/channel/${channelId}/buttons/permissions`,
        'PUT',
        perms,
        'Erro ao atualizar permissão',
    );

/** Links dinâmicos e exceções
 * (PUT /api/channel/:channelId/dynamic-links). */
export const updateDynamicLinks = (
    channelId: number,
    settings: DynamicLinksRequest,
): Promise<void> =>
    save(`/api/channel/${channelId}/dynamic-links`, 'PUT', settings, 'Erro ao atualizar configuração');

interface UserInfoResponse {
    success: boolean;
    message?: string;
    data?: UserLookupDTO;
}

/** Busca usuário por ID ou username (GET /api/user/info/:userParams),
 * para confirmar o novo dono antes de transferir. */
export const fetchUserInfo = async (usernameOrId: string): Promise<UserLookupDTO> => {
    const res = (await apiFetch(
        `/api/user/info/${encodeURIComponent(usernameOrId)}`,
    )) as UserInfoResponse;
    if (!res.data) throw new Error(res.message || 'Usuário não encontrado');
    return res.data;
};

/** Transfere a posse do canal (POST /api/channel/transfer). */
export const transferChannel = (newOwnerId: number, channelId: number): Promise<void> =>
    save('/api/channel/transfer', 'POST', { newOwnerId, channelId }, 'Erro ao transferir a posse');
