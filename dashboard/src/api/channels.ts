import { DashboardData, Channel } from '../types';
import { apiFetch } from './client';

export const fetchDashboardData = async (channelId: string): Promise<DashboardData> => {
    const response = await apiFetch(`/api/channel/${channelId}`, {
        method: 'GET',
    });
    return response?.data;
};

export const fetchUserChannels = async (): Promise<Channel[]> => {
    const response = await apiFetch(`/api/me/channels`, {
        method: 'GET',
    });
    return response?.data || [];
};

export const transferChannel = async (newOwnerId: number, channelId: number) => {
	return apiFetch(`/api/channel/transfer`, {
		method: 'POST',
		body: JSON.stringify({ newOwnerId, channelId }),
	});
};

export const fetchUserInfo = async (usernameOrId: string) => {
    return apiFetch(`/api/user/info/${usernameOrId}`, {
        method: 'GET',
    });
};

export const disconnectChannel = async (channelId: number) => {
    return apiFetch(`/api/channel/${channelId}`, {
        method: 'DELETE',
    });
};

/* ===== Channel Separator ===== */

export const getChannelSeparator = async (channelId: number): Promise<any> => {
    return apiFetch(`/api/channel/${channelId}/separator`, { method: 'GET' });
};

export const saveChannelSeparator = async (channelId: number, data: { type?: string; emojiText: string; emojiId: string; emojiEntitiesJSON: string }): Promise<any> => {
    return apiFetch(`/api/channel/${channelId}/separator`, {
        method: 'PUT',
        body: JSON.stringify(data),
    });
};

export const deleteChannelSeparator = async (channelId: number): Promise<any> => {
    return apiFetch(`/api/channel/${channelId}/separator`, { method: 'DELETE' });
};
