import { Button } from '../types';
import { apiFetch } from './client';

export const createButton = async (channelId: number, button: Partial<Button>) => {
    return apiFetch(`/api/channel/${channelId}/buttons`, {
        method: 'POST',
        body: JSON.stringify({
            nameButton: button.nameButton,
            buttonUrl: button.buttonUrl || undefined,
        }),
    });
};

export const updateButton = async (channelId: number, buttonId: string, button: Partial<Button>) => {
    return apiFetch(`/api/channel/${channelId}/buttons/${buttonId}`, {
        method: 'PUT',
        body: JSON.stringify(button),
    });
};

export const deleteButton = async (channelId: number, buttonId: string) => {
    return apiFetch(`/api/channel/${channelId}/buttons/${buttonId}`, {
        method: 'DELETE',
    });
};

export const updateLayoutButtons = async (channelId: number, layout: any[][]) => {
    return apiFetch(`/api/channel/${channelId}/buttons/layout`, {
        method: 'PUT',
        body: JSON.stringify({ layout }),
    });
};
