export function getChannelIdFromUrl(): string | null {
  const match = window.location.pathname.match(/\/dashboard\/(-?\d+)/);
  return match ? match[1] : null;
}

export function isChannelsRoute(): boolean {
  return window.location.pathname.startsWith('/me/channels');
}

export function isRootRoute(): boolean {
  return window.location.pathname === '/' || window.location.pathname === '';
}

export function isAdminDashRoute(): boolean {
  return window.location.pathname.startsWith('/admin/dash');
}

export type AdminTabId = 'overview' | 'users' | 'channels' | 'notice' | 'config' | 'audit' | 'logs';

export function getInitialAdminTabFromUrl(): AdminTabId {
  const tab = new URLSearchParams(window.location.search).get('tab');
  if (tab === 'logs') return 'logs';
  if (tab === 'users' || tab === 'channels' || tab === 'notice' || tab === 'config' || tab === 'audit') return tab as AdminTabId;
  return 'overview';
}

export function getInitialLogsChannelIdFromUrl(): string {
  return new URLSearchParams(window.location.search).get('channelId') || '';
}
