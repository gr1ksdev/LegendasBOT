import { apiFetch } from './client';
import type { ButtonDTO } from '../types.generated';

interface SaveResponse {
    success: boolean;
    message?: string;
    data?: ButtonDTO;
}

export interface ButtonPayload {
    nameButton: string;
    buttonUrl: string;
    style: string;
}

function ensureSuccess(res: SaveResponse | null, fallback: string): void {
    if (res && res.success === false) throw new Error(res.message || fallback);
}

/** Cria botão no canal; a posição final vai no PUT de layout. */
export const createButton = async (channelId: number, payload: ButtonPayload): Promise<ButtonDTO> => {
    const res = (await apiFetch(`/api/channel/${channelId}/buttons`, {
        method: 'POST',
        body: JSON.stringify(payload),
    })) as SaveResponse | null;
    ensureSuccess(res, 'Erro ao criar o botão');
    if (!res?.data?.buttonId) throw new Error('A API não devolveu o botão criado');
    return res.data;
};

/** Atualiza nome, URL e cor (style) de um botão existente. */
export const updateButton = async (
    channelId: number,
    buttonId: string,
    payload: ButtonPayload,
): Promise<void> => {
    const res = (await apiFetch(`/api/channel/${channelId}/buttons/${buttonId}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    })) as SaveResponse | null;
    ensureSuccess(res, 'Erro ao atualizar o botão');
};

export const deleteButton = async (channelId: number, buttonId: string): Promise<void> => {
    const res = (await apiFetch(`/api/channel/${channelId}/buttons/${buttonId}`, {
        method: 'DELETE',
    })) as SaveResponse | null;
    ensureSuccess(res, 'Erro ao excluir o botão');
};

export interface ButtonLayoutItem {
    buttonId: string;
    positionX: number;
    positionY: number;
}

/** Salva as posições x/y exatas da grade (linhas vazias preservam o y). */
export const updateButtonsLayout = async (
    channelId: number,
    layout: ButtonLayoutItem[][],
): Promise<void> => {
    const res = (await apiFetch(`/api/channel/${channelId}/buttons/layout`, {
        method: 'PUT',
        body: JSON.stringify({ layout }),
    })) as SaveResponse | null;
    ensureSuccess(res, 'Erro ao salvar as posições dos botões');
};
