import type { components, paths } from './schema';

export type LoginResponse = paths['/api/login']['post']['responses'][200]['content']['application/json'];
export type Me = components['schemas']['Me'];
export type AdminOverview = components['schemas']['AdminOverview'];
export type AdminUser = components['schemas']['AdminUser'];
export type AdminChannel = components['schemas']['AdminChannel'];
export type AdminSetting = components['schemas']['AdminSetting'];
export type AccountInfo = components['schemas']['AccountInfo'];
export type MTProtoStatus = components['schemas']['MTProtoStatus'];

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
 * Client da API da v3.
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

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    if (!this.token) {
      throw new ApiError(401, 'não autenticado');
    }
    const headers: Record<string, string> = { Authorization: `Bearer ${this.token}` };
    if (init.body) {
      headers['Content-Type'] = 'application/json';
    }
    const res = await fetch(`${this.baseUrl}${path}`, { ...init, headers: { ...headers, ...(init.headers ?? {}) } });
    if (!res.ok) {
      throw new ApiError(res.status, `falha (${res.status})`);
    }
    return (await res.json()) as T;
  }

  async login(initData: string, userID: number): Promise<LoginResponse> {
    const res = await fetch(`${this.baseUrl}/api/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'x-telegram-init-data': initData },
      body: JSON.stringify({ userID }),
    });
    if (!res.ok) {
      throw new ApiError(res.status, `login falhou (${res.status})`);
    }
    const data = (await res.json()) as LoginResponse;
    this.token = data.token;
    return data;
  }

  me(): Promise<Me> {
    return this.request<Me>('/api/me');
  }

  adminOverview(): Promise<AdminOverview> {
    return this.request<AdminOverview>('/api/admin/overview');
  }

  adminUsers(limit = 50, offset = 0): Promise<{ items: AdminUser[]; total: number }> {
    return this.request(`/api/admin/users?limit=${limit}&offset=${offset}`);
  }

  adminChannels(limit = 50, offset = 0): Promise<{ items: AdminChannel[]; total: number }> {
    return this.request(`/api/admin/channels?limit=${limit}&offset=${offset}`);
  }

  adminSettings(): Promise<{ items: AdminSetting[] }> {
    return this.request('/api/admin/settings');
  }

  async saveSetting(key: string, value: unknown): Promise<void> {
    await this.request(`/api/admin/settings/${encodeURIComponent(key)}`, {
      method: 'PUT',
      body: JSON.stringify(value),
    });
  }

  async deleteSetting(key: string): Promise<void> {
    await this.request(`/api/admin/settings/${encodeURIComponent(key)}`, { method: 'DELETE' });
  }

  accountInfo(): Promise<AccountInfo> {
    return this.request<AccountInfo>('/api/account');
  }

  accountStatus(): Promise<MTProtoStatus> {
    return this.request<MTProtoStatus>('/api/account/status');
  }

  accountConnect(phone: string): Promise<MTProtoStatus> {
    return this.request<MTProtoStatus>('/api/account/connect', { method: 'POST', body: JSON.stringify({ phone }) });
  }

  accountVerify(code: string): Promise<MTProtoStatus> {
    return this.request<MTProtoStatus>('/api/account/verify', { method: 'POST', body: JSON.stringify({ code }) });
  }

  accountPassword(password: string): Promise<MTProtoStatus> {
    return this.request<MTProtoStatus>('/api/account/password', { method: 'POST', body: JSON.stringify({ password }) });
  }

  async accountDisconnect(): Promise<void> {
    await this.request('/api/account', { method: 'DELETE' });
  }
}
