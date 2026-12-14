import { apiFetch } from './client';

export interface AuthRequestBody {
    channelID: number;
    user: {
        id: number;
        first_name: string;
        last_name: string;
        username: string;
        photo_url: string;
        auth_date: string;
        hash: string;
    };
}

export const login = async (initData: string, userID: number) => {
    return apiFetch('/api/login', {
        method: 'POST',
        headers: {
            'x-telegram-init-data': initData,
        },
        body: JSON.stringify({ userID }),
    });
};
