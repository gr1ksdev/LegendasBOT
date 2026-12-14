import { apiFetch } from './client';
import type { ChannelDTO } from '../types.generated';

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
