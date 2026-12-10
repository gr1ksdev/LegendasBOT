import { useCallback, useEffect, useState } from 'react';

import type { AccountInfo, ApiClient, MTProtoStatus } from '../api/client';

const inputClass =
  'mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-sm outline-none focus:border-emerald-500';

export function AccountPanel({ client }: { client: ApiClient }) {
  const [info, setInfo] = useState<AccountInfo | null>(null);
  const [status, setStatus] = useState<MTProtoStatus | null>(null);
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const refresh = useCallback(async () => {
    setError(null);
    try {
      setInfo(await client.accountInfo());
      setStatus(await client.accountStatus());
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao carregar conta');
    }
  }, [client]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (fn: () => Promise<MTProtoStatus | void>) => {
    setBusy(true);
    setError(null);
    try {
      const res = await fn();
      if (res) {
        setStatus(res);
      }
      if (!res || res.step === 'done') {
        await refresh();
        setCode('');
        setPassword('');
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha na operação');
    } finally {
      setBusy(false);
    }
  };

  const step = status?.step;

  return (
    <section className="space-y-4">
      {info?.connected ? (
        <div className="rounded-xl border border-emerald-900 bg-emerald-950/30 p-4 text-sm">
          <p className="font-medium text-emerald-400">Conta conectada</p>
          <dl className="mt-3 grid grid-cols-2 gap-2">
            <dt className="text-slate-400">Usuário</dt>
            <dd>{info.firstName || '—'}</dd>
            <dt className="text-slate-400">Username</dt>
            <dd>@{info.username || '—'}</dd>
            <dt className="text-slate-400">ID</dt>
            <dd className="font-mono">{info.telegramUserId}</dd>
          </dl>
          <button
            onClick={() => void run(async () => client.accountDisconnect())}
            disabled={busy}
            className="mt-4 rounded-lg border border-red-900 px-3 py-1.5 text-sm text-red-400 hover:bg-red-950/40 disabled:opacity-40"
          >
            Desconectar
          </button>
        </div>
      ) : (
        <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-sm text-slate-300">
            Conecte sua conta Telegram para usar recursos avançados (edição via MTProto).
          </p>

          <label className="mt-4 block text-sm">
            <span className="text-slate-400">Telefone</span>
            <input
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              placeholder="+5511999999999"
              className={inputClass}
            />
          </label>
          <button
            onClick={() => void run(() => client.accountConnect(phone))}
            disabled={busy || !phone}
            className="mt-2 rounded-lg bg-emerald-600 px-3 py-1.5 text-sm hover:bg-emerald-500 disabled:opacity-40"
          >
            Enviar código
          </button>

          {step === 'code' && (
            <div className="mt-4 border-t border-slate-800 pt-4">
              <label className="block text-sm">
                <span className="text-slate-400">Código recebido</span>
                <input value={code} onChange={(e) => setCode(e.target.value)} placeholder="12345" className={inputClass} />
              </label>
              <button
                onClick={() => void run(() => client.accountVerify(code))}
                disabled={busy || !code}
                className="mt-2 rounded-lg bg-emerald-600 px-3 py-1.5 text-sm hover:bg-emerald-500 disabled:opacity-40"
              >
                Verificar
              </button>
            </div>
          )}

          {step === 'password' && (
            <div className="mt-4 border-t border-slate-800 pt-4">
              <label className="block text-sm">
                <span className="text-slate-400">Senha 2FA</span>
                <input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className={inputClass}
                />
              </label>
              <button
                onClick={() => void run(() => client.accountPassword(password))}
                disabled={busy || !password}
                className="mt-2 rounded-lg bg-emerald-600 px-3 py-1.5 text-sm hover:bg-emerald-500 disabled:opacity-40"
              >
                Confirmar senha
              </button>
            </div>
          )}
        </div>
      )}

      {status?.error && <p className="rounded-lg border border-red-900 bg-red-950/40 p-3 text-sm text-red-400">{status.error}</p>}
      {error && <p className="rounded-lg border border-red-900 bg-red-950/40 p-3 text-sm text-red-400">{error}</p>}
      {busy && <p className="text-sm text-slate-500">Processando…</p>}
    </section>
  );
}
