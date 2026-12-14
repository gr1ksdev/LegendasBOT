import { apiFetch } from './client';

interface SaveResponse {
    success: boolean;
    message?: string;
}

/** Salva a legenda padrão do canal (PUT /api/channel/:channelId/caption). */
export const updateDefaultCaption = async (channelId: number, caption: string): Promise<void> => {
    const res = (await apiFetch(`/api/channel/${channelId}/caption`, {
        method: 'PUT',
        body: JSON.stringify({ caption }),
    })) as SaveResponse | null;
    if (res && res.success === false) throw new Error(res.message || 'Erro ao salvar a legenda padrão');
};

export interface NewPackSettings {
    newPackCaption: string;
    newPackMessageButtons: boolean;
    newPackStickerButtons: boolean;
    newPackMessagePosition: 'above' | 'below';
    newPackReplyToSticker: boolean;
}

/** Salva a legenda e os controles do New Pack
 * (PUT /api/channel/:channelId/newpackcaption). */
export const updateNewPackCaption = async (
    channelId: number,
    payload: NewPackSettings,
): Promise<void> => {
    const res = (await apiFetch(`/api/channel/${channelId}/newpackcaption`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    })) as SaveResponse | null;
    if (res && res.success === false) throw new Error(res.message || 'Erro ao salvar o New Pack');
};
