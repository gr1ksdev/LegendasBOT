import { useEffect, Dispatch, SetStateAction } from 'react';
import { DashboardData, AdminDashboardData } from '../types';
import { login, fetchDashboardData, fetchUserChannels, fetchAdminDashboard } from '../api';
import { isChannelsRoute, isRootRoute, isAdminDashRoute } from '../lib/routes';

export type AuthState = 'idle' | 'authenticating' | 'authenticated' | 'error';

interface UseDashboardBootstrapParams {
  channelId: string | null;
  handleBlacklist: () => void;
  setLoading: Dispatch<SetStateAction<boolean>>;
  setAuthState: Dispatch<SetStateAction<AuthState>>;
  setAuthError: Dispatch<SetStateAction<string>>;
  setData: Dispatch<SetStateAction<DashboardData | null>>;
  setAdminData: Dispatch<SetStateAction<AdminDashboardData | null>>;
}

export function useDashboardBootstrap({ channelId, handleBlacklist, setLoading, setAuthState, setAuthError, setData, setAdminData }: UseDashboardBootstrapParams) {
  useEffect(() => {
    (async () => {
      setLoading(true);
      setAuthState('authenticating');

      const tg = window.Telegram?.WebApp;
      const initData = tg?.initData || '';
      const userID = tg?.initDataUnsafe?.user?.id || 0;

      try {
        if (isRootRoute()) {
          setAuthState('authenticated');
          setData({
            channel: null as any,
            user: {
              id: 0,
              first_name: 'Convidado',
              username: '',
              is_admin: false,
              is_blacklisted: false,
              isContribute: false,
              created_at: '',
              updated_at: '',
              channels: []
            }
          });
          return;
        }

        const authRes = await login(initData, userID);
        if (!authRes.success) throw new Error(authRes.message || 'Falha no login');

        if (authRes.data?.isBlacklisted) {
          handleBlacklist();
          return;
        }

        setAuthState('authenticated');

        // Re-loga uma única vez e refaz a chamada em caso de sessão expirada/401
        // (mantém autenticação cookie-only).
        const retryOn401 = async <T,>(fn: () => Promise<T>): Promise<T> => {
          try {
            return await fn();
          } catch (e: any) {
            if (e?.status !== 401) throw e;
            const tg = window.Telegram?.WebApp;
            const reInit = tg?.initData || '';
            const reUser = tg?.initDataUnsafe?.user?.id || 0;
            const re = await login(reInit, reUser);
            if (!re.success) throw e;
            return await fn();
          }
        };

        if (isAdminDashRoute()) {
          const response = await retryOn401(() => fetchAdminDashboard());
          setAdminData(response);
        } else if (isChannelsRoute()) {
          const response = await retryOn401(() => fetchUserChannels());
          const channelsData = Array.isArray(response) ? response : [];
          setData({
            channel: null as any,
            user: {
              id: userID,
              first_name: tg?.initDataUnsafe?.user?.first_name || 'Usuário',
              last_name: tg?.initDataUnsafe?.user?.last_name,
              photo_url: tg?.initDataUnsafe?.user?.photo_url,
              is_admin: false,
              is_blacklisted: false,
              isContribute: false,
              created_at: '',
              updated_at: '',
              channels: channelsData,
              username: tg?.initDataUnsafe?.user?.username || ''
            }
          });
        } else if (channelId) {
          const response = await retryOn401(() => fetchDashboardData(channelId));
          const dashRes = response;
          
          if (dashRes.user?.is_blacklisted) {
            handleBlacklist();
            return;
          }

          // Resolver conflito de posição entre botões e reações (se houver)
          if (dashRes.channel && dashRes.channel.buttons) {
            const { buttons, reactionPosition } = dashRes.channel;
            const hasConflict = buttons.some(b => b.positionY === reactionPosition);
            if (hasConflict) {
              const maxBtnY = buttons.reduce((max, b) => Math.max(max, b.positionY), -1);
              dashRes.channel.reactionPosition = maxBtnY + 1;
            }
          }

          setData(dashRes);
        }

        if (tg?.CloudStorage && initData) {
          tg.CloudStorage.setItem('initData', initData);
        }

      } catch (err: any) {
        console.warn('Auth/fetch failed, checking error:', err);
        const errMsg = err?.message || 'Erro na autenticação';

        // @ts-ignore
        if (import.meta.env.DEV) {
          const { fallbackData, mockAdminData } = await import('../mockData');
          setAuthState('authenticated');
          if (isAdminDashRoute()) setAdminData(mockAdminData);
          else if (isChannelsRoute()) setData({ channel: null as any, user: { ...fallbackData.user, channels: mockAdminData.channels } });
          else setData(fallbackData);
        } else {
          setAuthState('error');
          setAuthError(errMsg);
        }
      } finally {
        setLoading(false);
      }
    })();
  }, [channelId, handleBlacklist]);
}
