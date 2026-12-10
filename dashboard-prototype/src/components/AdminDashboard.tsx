import { useMemo, useState } from 'react';
import { Ban, Megaphone, RotateCcw, Send } from 'lucide-react';

import type { BroadcastJob, ChannelSummary, MockUser } from '../data/mock';
import { mockSettings } from '../data/mock';

type Section = 'overview' | 'users' | 'channels' | 'settings' | 'broadcast';

const sections: { id: Section; label: string }[] = [
  { id: 'overview', label: 'Visão geral' },
  { id: 'users', label: 'Usuários' },
  { id: 'channels', label: 'Canais' },
  { id: 'settings', label: 'Configurações' },
  { id: 'broadcast', label: 'Broadcast' },
];

const inputClass =
  'mt-1 w-full rounded-lg border border-slate-700 bg-[#0e1626] px-3 py-2 text-sm text-slate-100 outline-none focus:border-emerald-500';

function StatCard({ label, value, hint }: { label: string; value: number; hint: string }) {
  return (
    <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
      <p className="text-sm text-slate-400">{label}</p>
      <p className="mt-1 text-3xl font-semibold tracking-tight text-slate-50">{value}</p>
      <p className="mt-1 text-xs text-slate-500">{hint}</p>
    </div>
  );
}

export function AdminDashboard({
  users,
  channels,
  broadcasts,
  setBroadcasts,
}: {
  users: MockUser[];
  channels: ChannelSummary[];
  broadcasts: BroadcastJob[];
  setBroadcasts: React.Dispatch<React.SetStateAction<BroadcastJob[]>>;
}) {
  const [section, setSection] = useState<Section>('overview');
  const [audience, setAudience] = useState<'users' | 'channels' | 'single'>('users');
  const [targetId, setTargetId] = useState('');
  const [text, setText] = useState('');
  const [previewCount, setPreviewCount] = useState<number | null>(null);

  const activeBroadcasts = useMemo(() => broadcasts.filter((b) => b.status === 'sending').length, [broadcasts]);

  const countFor = (aud: string) =>
    aud === 'users' ? users.filter((u) => !u.isBlacklisted).length : aud === 'channels' ? channels.length : targetId ? 1 : 0;

  const createBroadcast = () => {
    if (!text.trim()) return;
    const job: BroadcastJob = {
      id: crypto.randomUUID(),
      audience,
      status: 'queued',
      total: countFor(audience),
      sent: 0,
      failed: 0,
      skipped: 0,
      text: text.trim(),
      createdAt: new Date().toISOString(),
    };
    setBroadcasts((prev) => [job, ...prev]);
    setText('');
  };

  const cancelBroadcast = (id: string) =>
    setBroadcasts((prev) => prev.map((b) => (b.id === id ? { ...b, status: 'canceled' as const } : b)));

  const retryBroadcast = (id: string) =>
    setBroadcasts((prev) =>
      prev.map((b) => (b.id === id ? { ...b, status: 'queued' as const, failed: 0 } : b)),
    );

  return (
    <div className="space-y-4">
      <nav className="flex flex-wrap gap-1 rounded-xl border border-slate-800 bg-[#111a2e] p-1" aria-label="Admin">
        {sections.map((s) => (
          <button
            key={s.id}
            type="button"
            onClick={() => setSection(s.id)}
            className={`rounded-lg px-3 py-1.5 text-sm ${
              section === s.id ? 'bg-emerald-600 text-white' : 'text-slate-300 hover:bg-slate-800'
            }`}
          >
            {s.label}
          </button>
        ))}
      </nav>

      {section === 'overview' && (
        <div className="grid gap-3 sm:grid-cols-3">
          <StatCard label="Usuários" value={users.length} hint={`${users.filter((u) => u.role === 'admin' || u.role === 'owner').length} administradores`} />
          <StatCard label="Canais vinculados" value={channels.length} hint="Em todos os usuários" />
          <StatCard label="Broadcasts ativos" value={activeBroadcasts} hint="Envios em andamento" />
        </div>
      )}

      {section === 'users' && (
        <div className="overflow-x-auto rounded-xl border border-slate-800 bg-[#111a2e]">
          <table className="w-full min-w-[640px] text-left text-sm">
            <thead className="text-slate-400">
              <tr>
                <th className="p-3 font-medium">Usuário</th>
                <th className="p-3 font-medium">Username</th>
                <th className="p-3 font-medium">Perfil</th>
                <th className="p-3 font-medium">Canais</th>
                <th className="p-3 font-medium">Status</th>
              </tr>
            </thead>
            <tbody>
              {users.map((u) => (
                <tr key={u.userId} className="border-t border-slate-800">
                  <td className="p-3">
                    <span className="block font-medium text-slate-100">{u.firstName}</span>
                    <span className="block font-mono text-xs text-slate-500">{u.userId}</span>
                  </td>
                  <td className="p-3 text-slate-400">{u.username ? `@${u.username}` : '—'}</td>
                  <td className="p-3 capitalize">{u.role}</td>
                  <td className="p-3">{u.channelsCount}</td>
                  <td className="p-3">
                    {u.isBlacklisted ? (
                      <span className="inline-flex items-center gap-1 text-red-400">
                        <Ban className="h-3.5 w-3.5" /> Bloqueado
                      </span>
                    ) : (
                      <span className="text-emerald-400">Ativo</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {section === 'channels' && (
        <div className="overflow-x-auto rounded-xl border border-slate-800 bg-[#111a2e]">
          <table className="w-full min-w-[560px] text-left text-sm">
            <thead className="text-slate-400">
              <tr>
                <th className="p-3 font-medium">Canal</th>
                <th className="p-3 font-medium">Username</th>
                <th className="p-3 font-medium">Dono</th>
                <th className="p-3 font-medium">Atualizado</th>
              </tr>
            </thead>
            <tbody>
              {channels.map((c) => {
                const owner = users.find((u) => u.userId === c.ownerId);
                return (
                  <tr key={c.channelId} className="border-t border-slate-800">
                    <td className="p-3">
                      <span className="block font-medium text-slate-100">{c.title}</span>
                      <span className="block font-mono text-xs text-slate-500">{c.channelId}</span>
                    </td>
                    <td className="p-3 text-slate-400">{c.username ? `@${c.username}` : '—'}</td>
                    <td className="p-3">{owner?.firstName ?? c.ownerId}</td>
                    <td className="p-3 text-slate-400">{new Date(c.updatedAt).toLocaleDateString('pt-BR')}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {section === 'settings' && (
        <div className="space-y-2">
          {mockSettings.map((s) => (
            <div key={s.key} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[#111a2e] px-4 py-3">
              <code className="text-sm text-emerald-400">{s.key}</code>
              <span className="rounded-md bg-[#0e1626] px-2 py-1 font-mono text-xs text-slate-300">
                {typeof s.value === 'string' ? s.value : JSON.stringify(s.value)}
              </span>
            </div>
          ))}
        </div>
      )}

      {section === 'broadcast' && (
        <div className="space-y-4">
          <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block text-sm">
                <span className="text-slate-400">Audiência</span>
                <select value={audience} onChange={(e) => setAudience(e.target.value as typeof audience)} className={inputClass}>
                  <option value="users">Usuários</option>
                  <option value="channels">Canais</option>
                  <option value="single">Um alvo</option>
                </select>
              </label>
              {audience === 'single' && (
                <label className="block text-sm">
                  <span className="text-slate-400">ID do alvo (negativo = canal)</span>
                  <input value={targetId} onChange={(e) => setTargetId(e.target.value)} placeholder="-1001234567890" className={`${inputClass} font-mono`} />
                </label>
              )}
              <label className="block text-sm sm:col-span-2">
                <span className="text-slate-400">Mensagem</span>
                <textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} placeholder="Texto do aviso para todos…" className={inputClass} />
              </label>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <button type="button" onClick={() => setPreviewCount(countFor(audience))} className="rounded-lg border border-slate-700 px-3 py-1.5 text-sm hover:bg-slate-800">
                Prévia da audiência
              </button>
              <button
                type="button"
                onClick={createBroadcast}
                disabled={!text.trim()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-emerald-500 disabled:opacity-40"
              >
                <Send className="h-4 w-4" /> Enviar broadcast
              </button>
              {previewCount !== null && <span className="text-sm text-slate-400">{previewCount} destinatário(s)</span>}
            </div>
          </div>

          <div className="space-y-2">
            {broadcasts.map((b) => (
              <div key={b.id} className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-sm">
                    <span className="font-medium capitalize text-slate-100">{b.audience}</span>
                    <span className="ml-2 text-slate-400">{b.text}</span>
                  </p>
                  <span className={`text-sm ${b.status === 'done' ? 'text-emerald-400' : b.status === 'canceled' ? 'text-red-400' : 'text-amber-400'}`}>
                    {b.status}
                  </span>
                </div>
                <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-800">
                  <div
                    className="h-full rounded-full bg-emerald-500"
                    style={{ width: `${b.total > 0 ? Math.round(((b.sent + b.failed + b.skipped) / b.total) * 100) : 0}%` }}
                  />
                </div>
                <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500">
                  <span>
                    {b.sent}/{b.total} enviados · {b.failed} falhas · {b.skipped} ignorados
                  </span>
                  <span className="flex gap-2">
                    {(b.status === 'queued' || b.status === 'sending') && (
                      <button type="button" onClick={() => cancelBroadcast(b.id)} className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-1 text-slate-300 hover:bg-slate-800">
                        <Ban className="h-3 w-3" /> Cancelar
                      </button>
                    )}
                    {b.status === 'done' && b.failed > 0 && (
                      <button type="button" onClick={() => retryBroadcast(b.id)} className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-1 text-slate-300 hover:bg-slate-800">
                        <RotateCcw className="h-3 w-3" /> Retentar falhas
                      </button>
                    )}
                  </span>
                </div>
              </div>
            ))}
            {broadcasts.length === 0 && (
              <p className="flex items-center gap-2 text-sm text-slate-500">
                <Megaphone className="h-4 w-4" /> Nenhum broadcast ainda.
              </p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
