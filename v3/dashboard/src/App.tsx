import { useEffect, useMemo, useState } from 'react';

import { ApiClient, ApiError } from './api/client';
import type { Me } from './api/client';

const telegram = window.Telegram?.WebApp;

export default function App() {
  const client = useMemo(() => new ApiClient(), []);

  const [initData, setInitData] = useState(telegram?.initData ?? '');
  const [userID, setUserID] = useState(
    telegram?.initDataUnsafe?.user?.id ? String(telegram.initDataUnsafe.user.id) : '',
  );
  const [me, setMe] = useState<Me | null>(null);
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

  useEffect(() => {
    telegram?.ready();
    telegram?.expand();
    if (telegram?.initData && telegram.initDataUnsafe?.user?.id) {
      void login();
    }
    // roda apenas no mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const logout = () => {
    client.logout();
    setMe(null);
  };

  return (
    <main className="flex min-h-screen items-center justify-center bg-slate-950 p-6 text-slate-100">
      <div className="w-full max-w-md rounded-2xl border border-slate-800 bg-slate-900 p-6 shadow-xl">
        <h1 className="text-xl font-semibold">LegendasBOT V3</h1>
        <p className="mt-1 text-sm text-slate-400">Dashboard mínima · login via Telegram</p>

        {me ? (
          <div className="mt-6 space-y-4">
            <dl className="grid grid-cols-2 gap-3 text-sm">
              <dt className="text-slate-400">User ID</dt>
              <dd className="font-mono">{me.userId}</dd>
              <dt className="text-slate-400">Papel</dt>
              <dd>
                <span className="rounded-full bg-emerald-500/10 px-2 py-0.5 text-emerald-400">
                  {me.role}
                </span>
              </dd>
            </dl>
            <button
              onClick={logout}
              className="w-full rounded-lg border border-slate-700 py-2 text-sm hover:bg-slate-800"
            >
              Sair
            </button>
          </div>
        ) : (
          <form
            className="mt-6 space-y-4"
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
          </form>
        )}
      </div>
    </main>
  );
}
