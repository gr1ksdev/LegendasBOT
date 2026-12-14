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
