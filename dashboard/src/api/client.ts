export class ApiError extends Error {
    status: number;
    constructor(message: string, status: number) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
    }
}

const csrfToken = (): string => {
    const match = document.cookie.match(/(?:^|; )csrf_token=([^;]*)/);
    return match ? decodeURIComponent(match[1]) : '';
};

export const apiFetch = async (url: string, options: RequestInit = {}) => {
    const method = (options.method || 'GET').toUpperCase();
    const response = await fetch(url, {
        ...options,
        credentials: 'include',
        headers: {
            'Content-Type': 'application/json',
            // Double-submit CSRF: o servidor exige header == cookie
            // nas mutações autenticadas por cookie.
            ...(method !== 'GET' && method !== 'HEAD' ? { 'X-CSRF-Token': csrfToken() } : {}),
            ...(options.headers || {}),
        },
    });

    if (!response.ok) {
        const errBody = await response.text().catch(() => '');
        // O backend responde { success: false, message } — mostra a
        // mensagem limpa, não o JSON cru.
        let message = errBody;
        try {
            const parsed = JSON.parse(errBody) as { message?: string };
            if (parsed.message) message = parsed.message;
        } catch {
            // corpo não-JSON: mantém o texto como veio
        }
        throw new ApiError(message || `API Error (${response.status})`, response.status);
    }

    if (response.status !== 204) {
        try {
            return await response.json();
        } catch {
            return null;
        }
    }
    return null;
};
