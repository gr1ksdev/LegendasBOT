import { apiFetch } from './client';
import type { LoginData } from '../types.generated';

export interface LoginResponse {
    success: boolean;
    message?: string;
    data?: LoginData;
}

/** Login pelo InitData do Telegram WebApp (validado no backend).
 * A resposta traz nome/foto sincronizados do Telegram. */
export const login = async (initData: string, userID: number): Promise<LoginResponse> => {
    return apiFetch('/api/login', {
        method: 'POST',
        headers: {
            'x-telegram-init-data': initData,
        },
        body: JSON.stringify({ userID }),
    });
};
