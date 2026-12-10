import { useCallback, useEffect, useState } from 'react';

import type { ApiClient, BroadcastInput, BroadcastJob } from '../api/client';

type Audience = 'users' | 'channels' | 'single';

const inputClass =
  'mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm outline-none focus:border-emerald-500';

export function BroadcastPanel({ client }: { client: ApiClient }) {
  const [audience, setAudience] = useState<Audience>('users');
  const [targetId, setTargetId] = useState('');
  const [text, setText] = useState('');
  const [mediaType, setMediaType] = useState('');
  const [mediaFileId, setMediaFileId] = useState('');
  const [sendAt, setSendAt] = useState('');
  const [previewCount, setPreviewCount] = useState<number | null>(null);
  const [jobs, setJobs] = useState<BroadcastJob[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState<string | null>(null);

  const loadJobs = useCallback(async () => {
    try {
      const res = await client.broadcasts();
      setJobs(res.items ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao listar broadcasts');
    }
  }, [client]);

  useEffect(() => {
    void loadJobs();
  }, [loadJobs]);

  const payload = (): BroadcastInput => {
    const input: BroadcastInput = {
      audience,
      text,
    };
    if (audience === 'single') {
      input.targetId = Number(targetId);
    }
    if (mediaFileId.trim()) {
      input.mediaFileId = mediaFileId.trim();
      input.mediaType = mediaType || 'photo';
    }
    if (sendAt) {
      input.sendAt = new Date(sendAt).toISOString();
    }
    return input;
  };

  const preview = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await client.broadcastPreviewCount(audience, audience === 'single' ? Number(targetId) : 0);
      setPreviewCount(res.count);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha na prévia');
    } finally {
      setBusy(false);
    }
  };

  const create = async () => {
    setBusy(true);
    setError(null);
    setCreated(null);
    try {
      const job = await client.createBroadcast(payload());
      setCreated(job.id ?? '');
      await loadJobs();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha ao enfileirar');
    } finally {
      setBusy(false);
    }
  };

  const act = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      await loadJobs();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'falha na operação');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="space-y-4">
      <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="block text-sm">
            <span className="text-slate-400">Audiência</span>
            <select value={audience} onChange={(e) => setAudience(e.target.value as Audience)} className={inputClass}>
              <option value="users">Usuários</option>
              <option value="channels">Canais</option>
              <option value="single">Um alvo</option>
            </select>
          </label>

          {audience === 'single' && (
            <label className="block text-sm">
              <span className="text-slate-400">ID do alvo (negativo = canal)</span>
              <input
                value={targetId}
                onChange={(e) => setTargetId(e.target.value)}
                inputMode="numeric"
                placeholder="-1001234567890"
                className={`${inputClass} font-mono`}
              />
            </label>
          )}

          <label className="block text-sm sm:col-span-2">
            <span className="text-slate-400">Mensagem (HTML)</span>
            <textarea
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={4}
              placeholder="Texto do aviso…"
              className={`${inputClass} font-normal`}
            />
          </label>

          <label className="block text-sm">
            <span className="text-slate-400">Tipo de mídia (opcional)</span>
            <select value={mediaType} onChange={(e) => setMediaType(e.target.value)} className={inputClass}>
              <option value="">—</option>
              <option value="photo">Foto</option>
              <option value="video">Vídeo</option>
              <option value="animation">GIF/Animação</option>
              <option value="document">Documento</option>
              <option value="audio">Áudio</option>
            </select>
          </label>

          <label className="block text-sm">
            <span className="text-slate-400">file_id da mídia (opcional)</span>
            <input value={mediaFileId} onChange={(e) => setMediaFileId(e.target.value)} className={`${inputClass} font-mono`} />
          </label>

          <label className="block text-sm sm:col-span-2">
            <span className="text-slate-400">Agendar para (opcional)</span>
            <input type="datetime-local" value={sendAt} onChange={(e) => setSendAt(e.target.value)} className={inputClass} />
          </label>
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={() => void preview()}
            disabled={busy}
            className="rounded-lg border border-slate-700 px-3 py-1.5 text-sm hover:bg-slate-800 disabled:opacity-40"
          >
            Prévia da audiência
          </button>
          <button
            type="button"
            onClick={() => void create()}
            disabled={busy || !text.trim()}
            className="rounded-lg bg-emerald-600 px-4 py-1.5 text-sm font-medium hover:bg-emerald-500 disabled:opacity-40"
          >
            Enviar broadcast
          </button>
          {previewCount !== null && <span className="text-sm text-slate-400">{previewCount} destinatário(s)</span>}
          {created && <span className="text-sm text-emerald-400">Job criado: <code>{created}</code></span>}
        </div>
      </div>

      {error && <p className="rounded-lg border border-red-900 bg-red-950/40 p-3 text-sm text-red-400">{error}</p>}

      <div className="overflow-x-auto rounded-xl border border-slate-800">
        <table className="w-full text-left text-sm">
          <thead className="bg-slate-900 text-slate-400">
            <tr>
              <th className="p-3">Job</th>
              <th className="p-3">Audiência</th>
              <th className="p-3">Status</th>
              <th className="p-3">Entregas</th>
              <th className="p-3">Ações</th>
            </tr>
          </thead>
          <tbody>
            {jobs.map((j) => (
              <tr key={j.id} className="border-t border-slate-800">
                <td className="p-3 font-mono text-xs">{j.id?.slice(0, 8)}…</td>
                <td className="p-3">{j.audience}</td>
                <td className="p-3">{j.status}</td>
                <td className="p-3 text-slate-400">
                  {j.sent ?? 0}/{j.total ?? 0} · falhas {j.failed ?? 0} · ignorados {j.skipped ?? 0}
                </td>
                <td className="p-3">
                  <div className="flex gap-2">
                    {(j.status === 'queued' || j.status === 'sending') && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void act(() => client.cancelBroadcast(j.id as string))}
                        className="rounded-lg border border-slate-700 px-2 py-1 text-xs hover:bg-slate-800 disabled:opacity-40"
                      >
                        Cancelar
                      </button>
                    )}
                    {j.status === 'done' && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void act(() => client.retryBroadcast(j.id as string))}
                        className="rounded-lg border border-slate-700 px-2 py-1 text-xs hover:bg-slate-800 disabled:opacity-40"
                      >
                        Retentar falhas
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {jobs.length === 0 && <p className="p-3 text-sm text-slate-500">Nenhum broadcast ainda.</p>}
      </div>
    </section>
  );
}
