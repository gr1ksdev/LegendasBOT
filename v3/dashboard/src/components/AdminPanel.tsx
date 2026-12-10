import { useCallback, useEffect, useState } from 'react';

import type { AdminChannel, AdminOverview, AdminSetting, AdminUser, ApiClient } from '../api/client';
import { BroadcastPanel } from './BroadcastPanel';

type Section = 'overview' | 'users' | 'channels' | 'settings' | 'broadcast';

const sections: { id: Section; label: string }[] = [
  { id: 'overview', label: 'Visão geral' },
  { id: 'users', label: 'Usuários' },
  { id: 'channels', label: 'Canais' },
  { id: 'settings', label: 'Configurações' },
  { id: 'broadcast', label: 'Broadcast' },
];

function Card({ label, value }: { label: string; value: number | string }) {
  return (
    <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
      <p className="text-xs uppercase tracking-wide text-slate-500">{label}</p>
      <p className="mt-1 text-2xl font-semibold">{value}</p>
    </div>
  );
}

export function AdminPanel({ client }: { client: ApiClient }) {
  const [section, setSection] = useState<Section>('overview');
  const [overview, setOverview] = useState<AdminOverview | null>(null);
  const [users, setUsers] = useState<{ items: AdminUser[]; total: number } | null>(null);
  const [channels, setChannels] = useState<{ items: AdminChannel[]; total: number } | null>(null);
  const [settings, setSettings] = useState<AdminSetting[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      switch (section) {
        case 'overview':
          setOverview(await client.adminOverview());
          break;
        case 'users':
          setUsers(await client.adminUsers());
          break;
        case 'channels':
          setChannels(await client.adminChannels());
          break;
        case 'settings': {
          const res = await client.adminSettings();
          setSettings(res.items);
          break;
        }
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao carregar');
    } finally {
      setLoading(false);
    }
  }, [client, section]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-4">
      <nav className="flex flex-wrap gap-2">
        {sections.map((s) => (
          <button
            type="button"
            key={s.id}
            onClick={() => setSection(s.id)}
            className={`rounded-lg px-3 py-1.5 text-sm ${
              section === s.id ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
            }`}
          >
            {s.label}
          </button>
        ))}
      </nav>

      {error && <p className="rounded-lg border border-red-900 bg-red-950/40 p-3 text-sm text-red-400">{error}</p>}
      {loading && <p className="text-sm text-slate-500">Carregando…</p>}

      {section === 'overview' && overview && (
        <div className="grid grid-cols-2 gap-3">
          <Card label="Usuários" value={overview.users ?? 0} />
          <Card label="Canais" value={overview.channels ?? 0} />
        </div>
      )}

      {section === 'users' && users && (
        <div className="overflow-x-auto rounded-xl border border-slate-800">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-900 text-slate-400">
              <tr>
                <th className="p-3">ID</th>
                <th className="p-3">Nome</th>
                <th className="p-3">Username</th>
                <th className="p-3">Admin</th>
                <th className="p-3">Blacklist</th>
              </tr>
            </thead>
            <tbody>
              {users.items.map((u) => (
                <tr key={u.userId} className="border-t border-slate-800">
                  <td className="p-3 font-mono text-xs">{u.userId}</td>
                  <td className="p-3">{u.firstName}</td>
                  <td className="p-3 text-slate-400">{u.username || '—'}</td>
                  <td className="p-3">{u.isAdmin ? '✅' : '—'}</td>
                  <td className="p-3">{u.isBlacklisted ? '🚫' : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="border-t border-slate-800 bg-slate-900 p-2 text-xs text-slate-500">{users.total} usuário(s)</p>
        </div>
      )}

      {section === 'channels' && channels && (
        <div className="overflow-x-auto rounded-xl border border-slate-800">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-900 text-slate-400">
              <tr>
                <th className="p-3">ID</th>
                <th className="p-3">Título</th>
                <th className="p-3">Dono</th>
              </tr>
            </thead>
            <tbody>
              {channels.items.map((c) => (
                <tr key={c.channelId} className="border-t border-slate-800">
                  <td className="p-3 font-mono text-xs">{c.channelId}</td>
                  <td className="p-3">{c.title}</td>
                  <td className="p-3 text-slate-400">
                    {c.ownerName || '—'} <span className="font-mono text-xs">({c.ownerId})</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="border-t border-slate-800 bg-slate-900 p-2 text-xs text-slate-500">{channels.total} canal(is)</p>
        </div>
      )}

      {section === 'broadcast' && <BroadcastPanel client={client} />}

      {section === 'settings' && settings && (
        <div className="space-y-3">
          {settings.map((s) => (
            <SettingRow key={s.key} setting={s} client={client} onChanged={load} />
          ))}
          {settings.length === 0 && <p className="text-sm text-slate-500">Nenhuma configuração.</p>}
        </div>
      )}
    </div>
  );
}

function SettingRow({ setting, client, onChanged }: { setting: AdminSetting; client: ApiClient; onChanged: () => void }) {
  const [value, setValue] = useState(JSON.stringify(setting.value ?? null));
  const [error, setError] = useState<string | null>(null);

  const save = async () => {
    setError(null);
    try {
      await client.saveSetting(setting.key, JSON.parse(value));
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'valor inválido');
    }
  };

  const remove = async () => {
    setError(null);
    try {
      await client.deleteSetting(setting.key);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao remover');
    }
  };

  return (
    <div className="rounded-xl border border-slate-800 bg-slate-900 p-3">
      <div className="flex items-center justify-between gap-2">
        <code className="text-sm text-emerald-400">{setting.key}</code>
        <div className="flex gap-2">
          <button type="button" onClick={save} className="rounded-lg bg-emerald-600 px-3 py-1 text-xs hover:bg-emerald-500">
            Salvar
          </button>
          <button onClick={remove} className="rounded-lg border border-slate-700 px-3 py-1 text-xs hover:bg-slate-800">
            Remover
          </button>
        </div>
      </div>
      <textarea
        value={value}
        onChange={(e) => setValue(e.target.value)}
        rows={2}
        className="mt-2 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs outline-none focus:border-emerald-500"
      />
      {error && <p className="mt-1 text-xs text-red-400">{error}</p>}
    </div>
  );
}
