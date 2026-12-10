import type { components, paths } from './schema';

export type LoginResponse = paths['/api/login']['post']['responses'][200]['content']['application/json'];
export type Me = components['schemas']['Me'];
export type AdminOverview = components['schemas']['AdminOverview'];
export type AdminUser = components['schemas']['AdminUser'];
export type AdminChannel = components['schemas']['AdminChannel'];
export type AdminSetting = components['schemas']['AdminSetting'];
export type AccountInfo = components['schemas']['AccountInfo'];
export type MTProtoStatus = components['schemas']['MTProtoStatus'];
export type AuthConfig = components['schemas']['AuthConfig'];
export type ChannelSummary = components['schemas']['ChannelSummary'];
export type ChannelDetail = components['schemas']['ChannelDetail'];
export type ChannelButton = components['schemas']['ChannelButton'];
export type MessagePermissions = components['schemas']['MessagePermissions'];
export type ButtonPermissions = components['schemas']['ButtonPermissions'];
export type BroadcastJob = components['schemas']['BroadcastJob'];
export type BroadcastInput = components['schemas']['BroadcastRequest'];

const TOKEN_KEY = 'legendasbot-v3-token';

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

  constructor(private readonly baseUrl = '') {
    try {
      this.token = localStorage.getItem(TOKEN_KEY);
    } catch {
      this.token = null;
    }
  }

  get isAuthenticated(): boolean {
    return this.token !== null;
  }

  private setToken(token: string): void {
    this.token = token;
    try {
      localStorage.setItem(TOKEN_KEY, token);
    } catch {
      // armazenamento indisponível: sessão só em memória
    }
  }

  logout(): void {
    this.token = null;
    try {
      localStorage.removeItem(TOKEN_KEY);
    } catch {
      // ignora
    }
  }

  private async throwError(res: Response, fallback: string): Promise<never> {
    let message = fallback;
    try {
      const data = JSON.parse(await res.text()) as { error?: unknown };
      if (typeof data.error === 'string' && data.error) {
        message = data.error;
      }
    } catch {
      // corpo não é JSON: mantém o fallback
    }
    throw new ApiError(res.status, message);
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
      await this.throwError(res, `falha (${res.status})`);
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
      await this.throwError(res, `login falhou (${res.status})`);
    }
    const data = (await res.json()) as LoginResponse;
    this.setToken(data.token);
    return data;
  }

  async authConfig(): Promise<AuthConfig> {
    const res = await fetch(`${this.baseUrl}/api/auth/config`);
    if (!res.ok) {
      return { devLoginEnabled: false };
    }
    return (await res.json()) as AuthConfig;
  }

  async devLogin(role?: string): Promise<LoginResponse> {
    const res = await fetch(`${this.baseUrl}/api/dev/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(role ? { role } : {}),
    });
    if (!res.ok) {
      await this.throwError(res, `login dev falhou (${res.status})`);
    }
    const data = (await res.json()) as LoginResponse;
    this.setToken(data.token);
    return data;
  }

  me(): Promise<Me> {
    return this.request<Me>('/api/me');
  }

  myChannels(): Promise<{ items: ChannelSummary[] }> {
    return this.request('/api/me/channels');
  }

  channel(channelId: number): Promise<ChannelDetail> {
    return this.request<ChannelDetail>(`/api/channel/${channelId}`);
  }

  updateChannelCaption(channelId: number, text: string, linkPreview: boolean): Promise<void> {
    return this.request(`/api/channel/${channelId}/caption`, {
      method: 'PUT',
      body: JSON.stringify({ text, linkPreview }),
    });
  }

  createChannelButton(channelId: number, button: ChannelButton): Promise<void> {
    return this.request(`/api/channel/${channelId}/buttons`, {
      method: 'POST',
      body: JSON.stringify(button),
    });
  }

  updateChannelButton(channelId: number, buttonId: string, button: ChannelButton): Promise<void> {
    return this.request(`/api/channel/${channelId}/buttons/${buttonId}`, {
      method: 'PUT',
      body: JSON.stringify(button),
    });
  }

  deleteChannelButton(channelId: number, buttonId: string): Promise<void> {
    return this.request(`/api/channel/${channelId}/buttons/${buttonId}`, { method: 'DELETE' });
  }

  updateButtonsLayout(channelId: number, positions: { id: string; row: number; col: number }[]): Promise<void> {
    return this.request(`/api/channel/${channelId}/buttons/layout`, {
      method: 'PUT',
      body: JSON.stringify({ positions }),
    });
  }

  updateMessagePermissions(channelId: number, perm: MessagePermissions): Promise<void> {
    return this.request(`/api/channel/${channelId}/message-permissions`, {
      method: 'PUT',
      body: JSON.stringify(perm),
    });
  }

  updateButtonPermissions(channelId: number, perm: ButtonPermissions): Promise<void> {
    return this.request(`/api/channel/${channelId}/button-permissions`, {
      method: 'PUT',
      body: JSON.stringify(perm),
    });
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

  broadcastPreviewCount(audience: string, targetId = 0): Promise<{ count: number }> {
    return this.request('/api/admin/broadcast/preview-count', {
      method: 'POST',
      body: JSON.stringify({ audience, targetId }),
    });
  }

  createBroadcast(input: BroadcastInput): Promise<BroadcastJob> {
    return this.request<BroadcastJob>('/api/admin/broadcast', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  }

  broadcasts(): Promise<{ items: BroadcastJob[]; total: number }> {
    return this.request('/api/admin/broadcasts');
  }

  async cancelBroadcast(id: string): Promise<void> {
    await this.request(`/api/admin/broadcasts/${id}/cancel`, { method: 'POST' });
  }

  async retryBroadcast(id: string): Promise<void> {
    await this.request(`/api/admin/broadcasts/${id}/retry`, { method: 'POST' });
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
