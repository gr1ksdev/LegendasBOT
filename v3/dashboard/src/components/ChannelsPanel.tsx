import { useCallback, useEffect, useState } from 'react';

import type {
  ApiClient,
  ButtonPermissions,
  ChannelButton,
  ChannelDetail,
  ChannelSummary,
  MessagePermissions,
} from '../api/client';

const defaultMessagePerms: MessagePermissions = {
  linkPreview: true,
  message: true,
  audio: true,
  video: true,
  photo: true,
  document: true,
  sticker: true,
  gif: true,
  reactions: true,
};

const defaultButtonPerms: ButtonPermissions = {
  message: true,
  audio: true,
  video: true,
  photo: true,
  document: true,
  sticker: true,
  gif: true,
};

const messageFields: { key: keyof MessagePermissions; label: string }[] = [
  { key: 'linkPreview', label: 'Link preview' },
  { key: 'message', label: 'Mensagem' },
  { key: 'audio', label: 'Áudio' },
  { key: 'video', label: 'Vídeo' },
  { key: 'photo', label: 'Foto' },
  { key: 'document', label: 'Documento' },
  { key: 'sticker', label: 'Sticker' },
  { key: 'gif', label: 'GIF' },
  { key: 'reactions', label: 'Reações' },
];

const buttonFields: { key: keyof ButtonPermissions; label: string }[] = [
  { key: 'message', label: 'Mensagem' },
  { key: 'audio', label: 'Áudio' },
  { key: 'video', label: 'Vídeo' },
  { key: 'photo', label: 'Foto' },
  { key: 'document', label: 'Documento' },
  { key: 'sticker', label: 'Sticker' },
  { key: 'gif', label: 'GIF' },
];

const smallInput =
  'w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-sm outline-none focus:border-emerald-500';

export function ChannelsPanel({ client }: { client: ApiClient }) {
  const [list, setList] = useState<ChannelSummary[]>([]);
  const [selectedID, setSelectedID] = useState<number | null>(null);
  const [detail, setDetail] = useState<ChannelDetail | null>(null);
  const [text, setText] = useState('');
  const [linkPreview, setLinkPreview] = useState(true);
  const [buttons, setButtons] = useState<ChannelButton[]>([]);
  const [newLabel, setNewLabel] = useState('');
  const [newURL, setNewURL] = useState('');
  const [newRow, setNewRow] = useState('0');
  const [newCol, setNewCol] = useState('0');
  const [msgPerms, setMsgPerms] = useState<MessagePermissions>(defaultMessagePerms);
  const [btnPerms, setBtnPerms] = useState<ButtonPermissions>(defaultButtonPerms);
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
        setButtons(res.buttons ?? []);
        setMsgPerms({ ...defaultMessagePerms, ...(res.messagePermissions ?? {}) });
        setBtnPerms({ ...defaultButtonPerms, ...(res.buttonPermissions ?? {}) });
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

  const act = async (fn: () => Promise<void>) => {
    if (selectedID === null) {
      return;
    }
    setLoading(true);
    setError(null);
    setSaved(false);
    try {
      await fn();
      await loadDetail(selectedID);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha na operação');
    } finally {
      setLoading(false);
    }
  };

  const updateButtonDraft = (index: number, patch: Partial<ChannelButton>) => {
    setButtons((prev) => prev.map((b, i) => (i === index ? { ...b, ...patch } : b)));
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

            <div className="mt-6 border-t border-slate-800 pt-4">
              <h4 className="text-sm font-medium">Botões da legenda</h4>
              <div className="mt-3 space-y-2">
                {buttons.map((b, i) => (
                  <div key={b.id ?? i} className="grid gap-2 rounded-lg border border-slate-800 bg-slate-950/60 p-2 sm:grid-cols-[1fr_1.4fr_64px_64px_auto_auto]">
                    <input value={b.label ?? ''} onChange={(e) => updateButtonDraft(i, { label: e.target.value })} placeholder="Rótulo" className={smallInput} />
                    <input value={b.url ?? ''} onChange={(e) => updateButtonDraft(i, { url: e.target.value })} placeholder="https://…" className={`${smallInput} font-mono`} />
                    <input type="number" value={b.row ?? 0} onChange={(e) => updateButtonDraft(i, { row: Number(e.target.value) })} title="Linha" className={smallInput} />
                    <input type="number" value={b.col ?? 0} onChange={(e) => updateButtonDraft(i, { col: Number(e.target.value) })} title="Coluna" className={smallInput} />
                    <button
                      type="button"
                      disabled={loading || !b.id}
                      onClick={() => void act(() => client.updateChannelButton(selectedID as number, b.id as string, b))}
                      className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs hover:bg-emerald-500 disabled:opacity-40"
                    >
                      Salvar
                    </button>
                    <button
                      type="button"
                      disabled={loading || !b.id}
                      onClick={() => void act(() => client.deleteChannelButton(selectedID as number, b.id as string))}
                      className="rounded-lg border border-red-900 px-3 py-1.5 text-xs text-red-400 hover:bg-red-950/40 disabled:opacity-40"
                    >
                      Excluir
                    </button>
                  </div>
                ))}
                {buttons.length === 0 && <p className="text-sm text-slate-500">Nenhum botão.</p>}
              </div>

              <div className="mt-3 grid gap-2 rounded-lg border border-slate-800 bg-slate-950/60 p-2 sm:grid-cols-[1fr_1.4fr_64px_64px_auto]">
                <input value={newLabel} onChange={(e) => setNewLabel(e.target.value)} placeholder="Novo rótulo" className={smallInput} />
                <input value={newURL} onChange={(e) => setNewURL(e.target.value)} placeholder="https://… ou @canal" className={`${smallInput} font-mono`} />
                <input type="number" value={newRow} onChange={(e) => setNewRow(e.target.value)} title="Linha" className={smallInput} />
                <input type="number" value={newCol} onChange={(e) => setNewCol(e.target.value)} title="Coluna" className={smallInput} />
                <button
                  type="button"
                  disabled={loading || !newLabel.trim() || !newURL.trim()}
                  onClick={() =>
                    void act(async () => {
                      await client.createChannelButton(selectedID as number, {
                        label: newLabel.trim(),
                        url: newURL.trim(),
                        row: Number(newRow) || 0,
                        col: Number(newCol) || 0,
                      });
                      setNewLabel('');
                      setNewURL('');
                    })
                  }
                  className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs hover:bg-emerald-500 disabled:opacity-40"
                >
                  Adicionar
                </button>
              </div>

              <button
                type="button"
                disabled={loading || buttons.length === 0}
                onClick={() =>
                  void act(() =>
                    client.updateButtonsLayout(
                      selectedID as number,
                      buttons.filter((b) => b.id).map((b) => ({ id: b.id as string, row: b.row ?? 0, col: b.col ?? 0 })),
                    ),
                  )
                }
                className="mt-3 rounded-lg border border-slate-700 px-3 py-1.5 text-xs hover:bg-slate-800 disabled:opacity-40"
              >
                Salvar layout
              </button>
            </div>

            <div className="mt-6 grid gap-4 border-t border-slate-800 pt-4 md:grid-cols-2">
              <div>
                <h4 className="text-sm font-medium">Permissões de mensagem</h4>
                <div className="mt-2 space-y-1.5">
                  {messageFields.map((f) => (
                    <label key={f.key} className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={Boolean(msgPerms[f.key])}
                        onChange={(e) => setMsgPerms((prev) => ({ ...prev, [f.key]: e.target.checked }))}
                        className="h-4 w-4 accent-emerald-500"
                      />
                      {f.label}
                    </label>
                  ))}
                </div>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void act(() => client.updateMessagePermissions(selectedID as number, msgPerms))}
                  className="mt-3 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs hover:bg-emerald-500 disabled:opacity-40"
                >
                  Salvar permissões
                </button>
              </div>

              <div>
                <h4 className="text-sm font-medium">Permissões de botões</h4>
                <div className="mt-2 space-y-1.5">
                  {buttonFields.map((f) => (
                    <label key={f.key} className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={Boolean(btnPerms[f.key])}
                        onChange={(e) => setBtnPerms((prev) => ({ ...prev, [f.key]: e.target.checked }))}
                        className="h-4 w-4 accent-emerald-500"
                      />
                      {f.label}
                    </label>
                  ))}
                </div>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void act(() => client.updateButtonPermissions(selectedID as number, btnPerms))}
                  className="mt-3 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs hover:bg-emerald-500 disabled:opacity-40"
                >
                  Salvar permissões
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
