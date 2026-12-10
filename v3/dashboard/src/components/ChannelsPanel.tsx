import { useCallback, useEffect, useState } from 'react';

import type { ApiClient, ChannelDetail, ChannelSummary } from '../api/client';

export function ChannelsPanel({ client }: { client: ApiClient }) {
  const [list, setList] = useState<ChannelSummary[]>([]);
  const [selectedID, setSelectedID] = useState<number | null>(null);
  const [detail, setDetail] = useState<ChannelDetail | null>(null);
  const [text, setText] = useState('');
  const [linkPreview, setLinkPreview] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [saved, setSaved] = useState(false);

  const loadList = useCallback(async () => {
    setError(null);
    try {
      const res = await client.myChannels();
      setList(res.items ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao listar canais');
    }
  }, [client]);

  const loadDetail = useCallback(
    async (channelId: number) => {
      setLoading(true);
      setError(null);
      setSaved(false);
      try {
        const res = await client.channel(channelId);
        setDetail(res);
        setText(res.defaultCaption?.text ?? '');
        setLinkPreview(res.defaultCaption?.linkPreview ?? true);
      } catch (e) {
        setError(e instanceof Error ? e.message : 'falha ao carregar canal');
        setDetail(null);
      } finally {
        setLoading(false);
      }
    },
    [client],
  );

  useEffect(() => {
    void loadList();
  }, [loadList]);

  const select = (id: number) => {
    setSelectedID(id);
    void loadDetail(id);
  };

  const save = async () => {
    if (selectedID === null) {
      return;
    }
    setLoading(true);
    setError(null);
    setSaved(false);
    try {
      await client.updateChannelCaption(selectedID, text, linkPreview);
      setSaved(true);
      await loadDetail(selectedID);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao salvar legenda');
    } finally {
      setLoading(false);
    }
  };

  return (
    <section className="grid gap-4 md:grid-cols-[240px_1fr]">
      <div className="space-y-2">
        <p className="text-xs uppercase tracking-wide text-slate-500">Meus canais</p>
        {list.length === 0 && <p className="text-sm text-slate-500">Nenhum canal vinculado ainda.</p>}
        {list.map((c) => (
          <button
            key={c.channelId}
            type="button"
            onClick={() => select(c.channelId)}
            className={`w-full rounded-lg border px-3 py-2 text-left text-sm ${
              selectedID === c.channelId
                ? 'border-emerald-600 bg-emerald-950/40'
                : 'border-slate-800 bg-slate-900 hover:bg-slate-800'
            }`}
          >
            <span className="block font-medium">{c.title}</span>
            <span className="block font-mono text-xs text-slate-500">{c.channelId}</span>
          </button>
        ))}
      </div>

      <div className="space-y-4">
        {error && <p className="rounded-lg border border-red-900 bg-red-950/40 p-3 text-sm text-red-400">{error}</p>}

        {!detail && !loading && <p className="text-sm text-slate-500">Selecione um canal para editar a legenda.</p>}
        {loading && <p className="text-sm text-slate-500">Carregando…</p>}

        {detail && (
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <h3 className="font-medium">{detail.title}</h3>
            <p className="mt-1 text-xs text-slate-500">
              Links dinâmicos: {detail.dynamicLinks ? 'ativos' : 'inativos'} · Reações nativas:{' '}
              {detail.nativeReactionsEnabled ? 'ativas' : 'inativas'} · Botões: {detail.buttons?.length ?? 0} ·
              Legendas customizadas: {detail.customCaptions?.length ?? 0}
            </p>

            <label className="mt-4 block text-sm">
              <span className="text-slate-400">Legenda padrão</span>
              <textarea
                value={text}
                onChange={(e) => setText(e.target.value)}
                rows={5}
                placeholder="Texto da legenda aplicada aos posts…"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm outline-none focus:border-emerald-500"
              />
            </label>

            <label className="mt-3 flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={linkPreview}
                onChange={(e) => setLinkPreview(e.target.checked)}
                className="h-4 w-4 accent-emerald-500"
              />
              Link preview nas mensagens de texto
            </label>

            <div className="mt-4 flex items-center gap-3">
              <button
                type="button"
                onClick={() => void save()}
                disabled={loading}
                className="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-medium hover:bg-emerald-500 disabled:opacity-40"
              >
                Salvar legenda
              </button>
              {saved && <span className="text-sm text-emerald-400">Salvo ✅</span>}
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
