import { useState } from 'react';
import { ArrowLeft, Eye, Plus, Save, Trash2 } from 'lucide-react';

import type { ButtonPermissions, ChannelButton, ChannelDetail, MessagePermissions } from '../data/mock';

type Tab = 'legenda' | 'botoes' | 'permissoes' | 'preview';

const tabs: { id: Tab; label: string }[] = [
  { id: 'legenda', label: 'Legenda' },
  { id: 'botoes', label: 'Botões' },
  { id: 'permissoes', label: 'Permissões' },
  { id: 'preview', label: 'Preview' },
];

const inputClass =
  'w-full rounded-lg border border-slate-700 bg-[#0e1626] px-3 py-2 text-sm text-slate-100 outline-none focus:border-emerald-500';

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

export function ChannelStudio({
  detail,
  onBack,
  onChange,
}: {
  detail: ChannelDetail;
  onBack: () => void;
  onChange: (next: ChannelDetail) => void;
}) {
  const [tab, setTab] = useState<Tab>('legenda');
  const [captionText, setCaptionText] = useState(detail.defaultCaption.text);
  const [linkPreview, setLinkPreview] = useState(detail.defaultCaption.linkPreview);
  const [buttons, setButtons] = useState<ChannelButton[]>(detail.buttons);
  const [newLabel, setNewLabel] = useState('');
  const [newUrl, setNewUrl] = useState('');
  const [msgPerms, setMsgPerms] = useState<MessagePermissions>(detail.messagePermissions);
  const [btnPerms, setBtnPerms] = useState<ButtonPermissions>(detail.buttonPermissions);
  const [saved, setSaved] = useState(false);

  const markSaved = (next: ChannelDetail) => {
    onChange(next);
    setSaved(true);
    window.setTimeout(() => setSaved(false), 2500);
  };

  const saveCaption = () =>
    markSaved({
      ...detail,
      defaultCaption: { text: captionText, linkPreview },
      buttons,
    });

  const saveButtons = () =>
    markSaved({
      ...detail,
      buttons,
      defaultCaption: { text: captionText, linkPreview },
    });

  const updateButton = (index: number, patch: Partial<ChannelButton>) =>
    setButtons((prev) => prev.map((b, i) => (i === index ? { ...b, ...patch } : b)));

  const addButton = () => {
    if (!newLabel.trim() || !newUrl.trim()) return;
    setButtons((prev) => [
      ...prev,
      { id: `new-${Date.now()}`, label: newLabel.trim(), url: newUrl.trim(), row: prev.length, col: 0 },
    ]);
    setNewLabel('');
    setNewUrl('');
  };

  const savePermissions = () => markSaved({ ...detail, messagePermissions: msgPerms, buttonPermissions: btnPerms });

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 px-3 py-1.5 text-sm text-slate-300 hover:bg-slate-800"
        >
          <ArrowLeft className="h-4 w-4" /> Meus canais
        </button>
        <div className="min-w-0">
          <h2 className="truncate text-lg font-semibold tracking-tight text-slate-50">{detail.title}</h2>
          <p className="truncate font-mono text-xs text-slate-500">{detail.channelId}</p>
        </div>
        {saved && <span className="text-sm text-emerald-400">Salvo neste protótipo</span>}
      </div>

      <nav className="flex flex-wrap gap-1 rounded-xl border border-slate-800 bg-[#111a2e] p-1" aria-label="Canal">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => setTab(t.id)}
            className={`rounded-lg px-3 py-1.5 text-sm ${tab === t.id ? 'bg-emerald-600 text-white' : 'text-slate-300 hover:bg-slate-800'}`}
          >
            {t.label}
          </button>
        ))}
      </nav>

      {tab === 'legenda' && (
        <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
          <label className="block text-sm">
            <span className="text-slate-400">Legenda padrão aplicada aos posts</span>
            <textarea value={captionText} onChange={(e) => setCaptionText(e.target.value)} rows={6} className={`${inputClass} mt-1`} />
          </label>
          <label className="mt-3 flex items-center gap-2 text-sm">
            <input type="checkbox" checked={linkPreview} onChange={(e) => setLinkPreview(e.target.checked)} className="h-4 w-4 accent-emerald-500" />
            Link preview nas mensagens de texto
          </label>
          <button type="button" onClick={saveCaption} className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-sm font-medium text-white hover:bg-emerald-500">
            <Save className="h-4 w-4" /> Salvar legenda
          </button>
        </div>
      )}

      {tab === 'botoes' && (
        <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
          <div className="space-y-2">
            {buttons.map((b, i) => (
              <div key={b.id} className="grid gap-2 rounded-lg border border-slate-800 bg-[#0e1626] p-2 sm:grid-cols-[1fr_1.4fr_64px_64px_auto]">
                <input value={b.label} onChange={(e) => updateButton(i, { label: e.target.value })} placeholder="Rótulo" className={inputClass} />
                <input value={b.url} onChange={(e) => updateButton(i, { url: e.target.value })} placeholder="https://…" className={`${inputClass} font-mono`} />
                <input type="number" value={b.row} onChange={(e) => updateButton(i, { row: Number(e.target.value) })} title="Linha" className={inputClass} />
                <input type="number" value={b.col} onChange={(e) => updateButton(i, { col: Number(e.target.value) })} title="Coluna" className={inputClass} />
                <button
                  type="button"
                  onClick={() => setButtons((prev) => prev.filter((_, idx) => idx !== i))}
                  className="inline-flex items-center justify-center rounded-lg border border-red-900 px-2 text-red-400 hover:bg-red-950/40"
                  aria-label={`Excluir ${b.label}`}
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            ))}
            {buttons.length === 0 && <p className="text-sm text-slate-500">Nenhum botão configurado.</p>}
          </div>

          <div className="mt-3 grid gap-2 rounded-lg border border-dashed border-slate-700 p-2 sm:grid-cols-[1fr_1.4fr_auto]">
            <input value={newLabel} onChange={(e) => setNewLabel(e.target.value)} placeholder="Novo rótulo" className={inputClass} />
            <input value={newUrl} onChange={(e) => setNewUrl(e.target.value)} placeholder="https://… ou @canal" className={`${inputClass} font-mono`} />
            <button type="button" onClick={addButton} disabled={!newLabel.trim() || !newUrl.trim()} className="inline-flex items-center justify-center gap-1 rounded-lg border border-slate-700 px-3 text-sm hover:bg-slate-800 disabled:opacity-40">
              <Plus className="h-4 w-4" /> Adicionar
            </button>
          </div>

          <button type="button" onClick={saveButtons} className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-sm font-medium text-white hover:bg-emerald-500">
            <Save className="h-4 w-4" /> Salvar botões e layout
          </button>
        </div>
      )}

      {tab === 'permissoes' && (
        <div className="grid gap-4 md:grid-cols-2">
          <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
            <h3 className="font-medium text-slate-100">Permissões de mensagem</h3>
            <div className="mt-3 space-y-1.5">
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
          </div>
          <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
            <h3 className="font-medium text-slate-100">Permissões de botões</h3>
            <div className="mt-3 space-y-1.5">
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
          </div>
          <button type="button" onClick={savePermissions} className="inline-flex w-fit items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-sm font-medium text-white hover:bg-emerald-500 md:col-span-2">
            <Save className="h-4 w-4" /> Salvar permissões
          </button>
        </div>
      )}

      {tab === 'preview' && (
        <div className="rounded-xl border border-slate-800 bg-[#111a2e] p-4">
          <p className="mb-3 flex items-center gap-1.5 text-sm text-slate-400">
            <Eye className="h-4 w-4" /> Como o post aparece no canal
          </p>
          <div className="mx-auto max-w-sm rounded-2xl border border-slate-700 bg-[#0e1626] p-4 shadow-xl">
            <p className="text-xs font-medium text-slate-400">{detail.title}</p>
            <div className="mt-3 aspect-video w-full rounded-lg bg-gradient-to-br from-emerald-900 via-[#123324] to-slate-900" />
            <p className="mt-3 whitespace-pre-line text-sm leading-relaxed text-slate-100">
              {detail.defaultCaption.text}
            </p>
            <p className="mt-2 whitespace-pre-line text-sm text-slate-300">{captionText}</p>
            <div className="mt-3 space-y-1.5">
              {buttons.map((b) => (
                <div key={b.id} className="rounded-lg bg-slate-800 px-3 py-2 text-center text-sm font-medium text-emerald-300">
                  {b.label}
                </div>
              ))}
            </div>
            <p className="mt-3 text-right text-xs text-slate-500">agora</p>
          </div>
        </div>
      )}
    </section>
  );
}
