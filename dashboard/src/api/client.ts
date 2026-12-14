export class ApiError extends Error {
    status: number;
    constructor(message: string, status: number) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
    }
}

export const apiFetch = async (url: string, options: RequestInit = {}) => {
    const response = await fetch(url, {
        ...options,
        credentials: 'include',
        headers: {
            'Content-Type': 'application/json',
            ...(options.headers || {}),
        },
    });

    if (!response.ok) {
        const errBody = await response.text().catch(() => '');
        throw new ApiError(errBody || `API Error (${response.status})`, response.status);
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
