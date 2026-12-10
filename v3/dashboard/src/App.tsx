import { useEffect, useMemo, useState } from 'react';

import { ApiClient, ApiError } from './api/client';
import type { Me } from './api/client';
import { AccountPanel } from './components/AccountPanel';
import { AdminPanel } from './components/AdminPanel';
import { ChannelsPanel } from './components/ChannelsPanel';

const telegram = window.Telegram?.WebApp;

type Tab = 'home' | 'channels' | 'account' | 'admin';

export default function App() {
  const client = useMemo(() => new ApiClient(), []);

  const [initData, setInitData] = useState(telegram?.initData ?? '');
  const [userID, setUserID] = useState(
    telegram?.initDataUnsafe?.user?.id ? String(telegram.initDataUnsafe.user.id) : '',
  );
  const [me, setMe] = useState<Me | null>(null);
  const [devLoginEnabled, setDevLoginEnabled] = useState(false);
  const [tab, setTab] = useState<Tab>('home');
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  const login = async () => {
    setLoading(true);
    setError(null);
    try {
      await client.login(initData, Number(userID));
      setMe(await client.me());
    } catch (e) {
      setError(e instanceof ApiError ? e.message : 'falha inesperada');
    } finally {
      setLoading(false);
    }
  };

  const devLogin = async () => {
    setLoading(true);
    setError(null);
    try {
      await client.devLogin();
      setMe(await client.me());
    } catch (e) {
      setError(e instanceof ApiError ? e.message : 'falha no login dev');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    telegram?.ready();
    telegram?.expand();
    void (async () => {
      try {
        const cfg = await client.authConfig();
        setDevLoginEnabled(cfg.devLoginEnabled);
      } catch {
        setDevLoginEnabled(false);
      }

      if (telegram?.initData && telegram.initDataUnsafe?.user?.id) {
        await login();
        return;
      }

      if (client.isAuthenticated) {
        try {
          setMe(await client.me());
        } catch {
          client.logout();
        }
      }
    })();
    // roda apenas no mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const logout = () => {
    client.logout();
    setMe(null);
    setTab('home');
  };

  return (
    <main className="min-h-screen bg-slate-950 p-6 text-slate-100">
      <div className="mx-auto w-full max-w-3xl">
        <h1 className="text-xl font-semibold">LegendasBOT V3</h1>
        <p className="mt-1 text-sm text-slate-400">Dashboard · login via Telegram</p>

        {!me ? (
          <div className="mx-auto mt-6 max-w-md rounded-2xl border border-slate-800 bg-slate-900 p-6 shadow-xl">
            <form
              className="space-y-4"
              onSubmit={(e) => {
                e.preventDefault();
                void login();
              }}
            >
              <label className="block text-sm">
                <span className="text-slate-400">User ID</span>
                <input
                  value={userID}
                  onChange={(e) => setUserID(e.target.value)}
                  inputMode="numeric"
                  placeholder="123456789"
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-sm outline-none focus:border-emerald-500"
                />
              </label>
              <label className="block text-sm">
                <span className="text-slate-400">initData do Telegram</span>
                <textarea
                  value={initData}
                  onChange={(e) => setInitData(e.target.value)}
                  rows={3}
                  placeholder="query_id=...&user=...&auth_date=...&hash=..."
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs outline-none focus:border-emerald-500"
                />
              </label>

              {error && <p className="text-sm text-red-400">{error}</p>}

              <button
                type="submit"
                disabled={loading || !initData || !userID}
                className="w-full rounded-lg bg-emerald-600 py-2 text-sm font-medium hover:bg-emerald-500 disabled:opacity-40"
              >
                {loading ? 'Entrando…' : 'Entrar'}
              </button>

              {devLoginEnabled && (
                <button
                  type="button"
                  onClick={() => void devLogin()}
                  disabled={loading}
                  className="w-full rounded-lg border border-amber-600 px-3 py-2 text-sm text-amber-400 hover:bg-amber-950/40 disabled:opacity-40"
                >
                  Entrar em modo dev
                </button>
              )}
            </form>
          </div>
        ) : (
          <div className="mt-6 space-y-4">
            <header className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900 px-4 py-3">
              <div className="text-sm">
                <span className="text-slate-400">ID </span>
                <span className="font-mono">{me.userId}</span>
                <span className="ml-3 rounded-full bg-emerald-500/10 px-2 py-0.5 text-emerald-400">{me.role}</span>
              </div>
              <div className="flex gap-2">
                <button
                  type="button"
                  onClick={() => setTab('home')}
                  className={`rounded-lg px-3 py-1.5 text-sm ${tab === 'home' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}
                >
                  Início
                </button>
                <button
                  type="button"
                  onClick={() => setTab('channels')}
                  className={`rounded-lg px-3 py-1.5 text-sm ${tab === 'channels' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}
                >
                  Canais
                </button>
                <button
                  type="button"
                  onClick={() => setTab('account')}
                  className={`rounded-lg px-3 py-1.5 text-sm ${tab === 'account' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}
                >
                  Conta
                </button>
                {me.role !== 'user' && (
                  <button
                    type="button"
                    onClick={() => setTab('admin')}
                    className={`rounded-lg px-3 py-1.5 text-sm ${tab === 'admin' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}
                  >
                    Admin
                  </button>
                )}
                <button
                  type="button"
                  onClick={logout}
                  className="rounded-lg border border-slate-700 px-3 py-1.5 text-sm hover:bg-slate-800"
                >
                  Sair
                </button>
              </div>
            </header>

            {tab === 'home' && (
              <section className="rounded-xl border border-slate-800 bg-slate-900 p-5 text-sm text-slate-300">
                <p>Bem-vindo ao painel da v3.</p>
                <p className="mt-2 text-slate-400">
                  Use <code className="text-emerald-400">/pb</code> no bot para montar posts, a aba Conta para
                  conectar seu Telegram ou a aba Admin para gerenciar o servidor.
                </p>
              </section>
            )}
            {tab === 'channels' && <ChannelsPanel client={client} />}
            {tab === 'account' && <AccountPanel client={client} />}
            {tab === 'admin' && <AdminPanel client={client} />}
          </div>
        )}
      </div>
    </main>
  );
}
