import type { components, paths } from './schema';

export type LoginResponse = paths['/api/login']['post']['responses'][200]['content']['application/json'];
export type Me = components['schemas']['Me'];

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

/**
 * Client mínimo da API da v3.
 * `initData` vem do Telegram WebApp (window.Telegram.WebApp.initData).
 */
export class ApiClient {
  private token: string | null = null;

  constructor(private readonly baseUrl = '') {}

  get isAuthenticated(): boolean {
    return this.token !== null;
  }

  logout(): void {
    this.token = null;
  }

  async login(initData: string, userID: number): Promise<LoginResponse> {
    const res = await fetch(`${this.baseUrl}/api/login`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'x-telegram-init-data': initData,
      },
      body: JSON.stringify({ userID }),
    });
    if (!res.ok) {
      throw new ApiError(res.status, `login falhou (${res.status})`);
    }
    const data = (await res.json()) as LoginResponse;
    this.token = data.token;
    return data;
  }

  async me(): Promise<Me> {
    if (!this.token) {
      throw new ApiError(401, 'não autenticado');
    }
    const res = await fetch(`${this.baseUrl}/api/me`, {
      headers: { Authorization: `Bearer ${this.token}` },
    });
    if (!res.ok) {
      throw new ApiError(res.status, `me falhou (${res.status})`);
    }
    return (await res.json()) as Me;
  }
}
