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

async function putChannelSetting(
    channelId: number,
    path: string,
    body: Record<string, unknown>,
    errorMessage: string,
): Promise<void> {
    const res = (await apiFetch(`/api/channel/${channelId}/${path}`, {
        method: 'PUT',
        body: JSON.stringify(body),
    })) as SaveResponse | null;
    if (res && res.success === false) throw new Error(res.message || errorMessage);
}

/** Salva os emojis de Reações/Vote, separados por vírgula
 * (PUT /api/channel/:channelId/reactions). */
export const updateReactions = (channelId: number, reactions: string): Promise<void> =>
    putChannelSetting(channelId, 'reactions', { reactions }, 'Erro ao salvar as reações');

/** Salva a linha da tira de Reações/Vote na grade de botões: a
 * tira entra antes dessa linha (0 = topo)
 * (PUT /api/channel/:channelId/reactions/position). */
export const updateReactionPosition = (
    channelId: number,
    reactionPosition: number,
): Promise<void> =>
    putChannelSetting(
        channelId,
        'reactions/position',
        { reactionPosition },
        'Erro ao ajustar a posição das reações',
    );

/** Salva os emojis fixos das reações nativas, separados por vírgula
 * (PUT /api/channel/:channelId/native-reactions). */
export const updateNativeReactions = (
    channelId: number,
    nativeReactions: string,
): Promise<void> =>
    putChannelSetting(
        channelId,
        'native-reactions',
        { nativeReactions },
        'Erro ao salvar as reações nativas',
    );

/** Troca o modo das reações nativas: fixo ou aleatório
 * (PUT /api/channel/:channelId/native-reactions/mode). */
export const updateNativeReactionMode = (
    channelId: number,
    mode: 'fixed' | 'random',
): Promise<void> =>
    putChannelSetting(
        channelId,
        'native-reactions/mode',
        { mode },
        'Erro ao alterar o modo das reações nativas',
    );

/** Liga/desliga as reações nativas do Telegram
 * (PUT /api/channel/:channelId/native-reactions/enabled). */
export const updateNativeReactionsEnabled = (
    channelId: number,
    enabled: boolean,
): Promise<void> =>
    putChannelSetting(
        channelId,
        'native-reactions/enabled',
        { enabled },
        'Erro ao alternar as reações nativas',
    );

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
