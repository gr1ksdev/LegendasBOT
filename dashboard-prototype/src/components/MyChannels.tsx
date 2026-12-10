import { useMemo, useState } from 'react';
import { ArrowRight, Search } from 'lucide-react';

import type { ChannelSummary } from '../data/mock';

export function MyChannels({
  channels,
  onOpen,
}: {
  channels: ChannelSummary[];
  onOpen: (channelId: number) => void;
}) {
  const [query, setQuery] = useState('');

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return channels;
    return channels.filter(
      (c) => c.title.toLowerCase().includes(q) || (c.username ?? '').toLowerCase().includes(q),
    );
  }, [channels, query]);

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight text-slate-50">Meus canais</h2>
          <p className="text-sm text-slate-400">{channels.length} canal(is) vinculados à sua conta</p>
        </div>
        <label className="relative block w-full max-w-xs">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Buscar canal…"
            className="w-full rounded-lg border border-slate-700 bg-[#111a2e] py-2 pl-9 pr-3 text-sm outline-none focus:border-emerald-500"
          />
        </label>
      </div>

      {filtered.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-700 bg-[#111a2e] p-8 text-center">
          <p className="font-medium text-slate-200">Nenhum canal encontrado</p>
          <p className="mx-auto mt-1 max-w-md text-sm text-slate-400">
            Adicione o bot como administrador de um canal e confirme o vínculo no Telegram para ele aparecer aqui.
          </p>
        </div>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {filtered.map((c) => (
            <button
              key={c.channelId}
              type="button"
              onClick={() => onOpen(c.channelId)}
              className="group rounded-xl border border-slate-800 bg-[#111a2e] p-4 text-left hover:border-emerald-700"
            >
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <p className="truncate font-medium text-slate-50">{c.title}</p>
                  <p className="mt-0.5 truncate text-sm text-slate-400">{c.username ? `@${c.username}` : 'Sem username'}</p>
                </div>
                <ArrowRight className="mt-1 h-4 w-4 shrink-0 text-slate-500 transition-transform group-hover:translate-x-0.5 group-hover:text-emerald-400" />
              </div>
              <p className="mt-3 truncate font-mono text-xs text-slate-500">{c.channelId}</p>
              <p className="mt-1 text-xs text-slate-500">
                Atualizado em {new Date(c.updatedAt).toLocaleDateString('pt-BR')}
              </p>
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
