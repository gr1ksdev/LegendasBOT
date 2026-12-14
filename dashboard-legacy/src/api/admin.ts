import { AdminDashboardData, AdminLogsFilters, AdminLogsResponse } from '../types';
import { apiFetch } from './client';

export const fetchAdminDashboard = async (): Promise<AdminDashboardData> => {
    const response = await apiFetch(`/api/admin/overview`);
    const data = response?.data || {};
    return { 
        success: true, // Assuming success if apiFetch didn't throw
        users: data.users || [], 
        channels: data.channels || [] 
    };
};

export interface NoticeButton {
    text: string;
    type: string;
    value: string;
}

export type NoticeTarget = 'channels' | 'users' | 'all' | 'single' | 'user_ids' | 'channel_ids';

export interface NoticeRequest {
    message: string;
    target: NoticeTarget;
    targetId?: number;
    targetIds?: number[];
    imageUrl: string;
    mediaType: 'photo' | 'video' | 'animation';
    buttons: NoticeButton[];
}

export const sendAdminNotice = async (initData: string, payload: NoticeRequest, idempotencyKey?: string) => {
    return apiFetch(`/api/admin/notice`, {
        method: 'POST',
        headers: {
            'Authorization': `tma ${initData}`,
            'x-telegram-init-data': initData,
            ...(idempotencyKey ? { 'Idempotency-Key': idempotencyKey } : {}),
        },
        body: JSON.stringify(payload),
    });
};

let cachedServerConfigData: any = null;

export const getCachedServerConfig = () => cachedServerConfigData;

export const fetchServerConfig = async () => {
    const response = await apiFetch(`/api/admin/config`, {
        method: 'GET',
    });
    if (response?.success) {
        cachedServerConfigData = response.data || response.config;
    }
    return response;
};

export const updateServerConfig = async (payload: {
    maintence: boolean;
    forceJoin: boolean;
    globalDefaultCaption: string;
    globalNewPackCaption: string;
    fixedPostBuilderEnabled: boolean;
    fixedPostBuilderKey: string;
    fixedPostBuilderPayload: string;
    logRetentionDays?: number;
    logsEnabled?: boolean;
}) => {
    const response = await apiFetch(`/api/admin/config`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    });
    if (response?.success) {
        cachedServerConfigData = response.data || response.config;
    }
    return response;
};

export const updateUserAdmin = async (userId: number) => {
    return apiFetch(`/api/admin/users/${userId}/admin`, {
        method: 'POST',
    });
};

export const updateUserBlacklist = async (userId: number) => {
    return apiFetch(`/api/admin/users/${userId}/blacklist`, {
        method: 'POST',
    });
};

export const fetchAuditCheckBot = async () => {
    return apiFetch('/api/admin/audit/checkbot');
};

export const bulkDeleteChannels = async (userId: number, channelIds: number[]) => {
    return apiFetch('/api/admin/audit/bulk-delete', {
        method: 'POST',
        body: JSON.stringify({ userId, channelIds }),
    });
};


export const fetchAdminLogs = async (filters: AdminLogsFilters = {}): Promise<AdminLogsResponse> => {
    const params = new URLSearchParams();
    Object.entries(filters).forEach(([key, value]) => {
        if (value !== undefined && value !== null && String(value).trim() !== '') {
            params.set(key, String(value));
        }
    });
    const response = await apiFetch(`/api/admin/logs?${params.toString()}`, {
        method: 'GET',
    });
    return response?.data || { events: [], total: 0, limit: filters.limit || 50, offset: filters.offset || 0 };
};

export const deleteAllAdminLogs = async (): Promise<{ deleted: number; message: string }> => {
    const response = await apiFetch('/api/admin/logs', {
        method: 'DELETE',
    });
    return response?.data;
};
