import { useEffect, useRef, useState } from "react";
import { Send, X } from "lucide-react";
import { fetchMyChannels } from "../api/channels";
import type { ChannelDTO } from "../types.generated";

/* Janela de novo post: bottom sheet que sobe de baixo ocupando até
 * ~75% da tela, aberta pelo botão "+" azul do footer.
 *
 * Publicar ainda não está ligado: não existe endpoint na API para
 * publicar texto direto no canal (POST /api/schedule exige a sessão
 * do PostBuilder). A UI fica pronta e o botão desabilitado com aviso
 * até o endpoint existir — próximo passo. */

const MAX_TEXT = 4096;
const CLOSE_ANIMATION_MS = 260;
const DRAG_CLOSE_THRESHOLD = 90;

interface Props {
  /** Usuário autenticado pelo Telegram (pode listar os canais). */
  authenticated: boolean;
  /** Canal da rota /dashboard/:channelId, se houver. */
  routeChannelId: number | null;
  onClose: () => void;
}

export function PostComposerSheet({ authenticated, routeChannelId, onClose }: Props) {
  const [entered, setEntered] = useState(false);
  const [closing, setClosing] = useState(false);
  const [dragY, setDragY] = useState(0);
  const [channels, setChannels] = useState<ChannelDTO[] | null>(null);
  const [channelsError, setChannelsError] = useState("");
  const [channelId, setChannelId] = useState<number | null>(routeChannelId);
  const [text, setText] = useState("");
  const dragStart = useRef<number | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const closeTimer = useRef<number | undefined>(undefined);

  const close = () => {
    if (closing) return;
    setClosing(true);
    closeTimer.current = window.setTimeout(onClose, CLOSE_ANIMATION_MS);
  };

  // Animação de entrada + foco inicial + Esc fecha.
  useEffect(() => {
    const frame = requestAnimationFrame(() => setEntered(true));
    textareaRef.current?.focus({ preventScroll: true });
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("keydown", onKey);
      window.clearTimeout(closeTimer.current);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Canais reais do usuário para o seletor.
  useEffect(() => {
    if (!authenticated) return;
    let cancelled = false;
    fetchMyChannels()
      .then((list) => {
        if (cancelled) return;
        setChannels(list);
        setChannelId((current) => {
          if (current !== null && list.some((channel) => channel.id === current)) return current;
          return list.length === 1 ? list[0].id : null;
        });
      })
      .catch(() => {
        if (!cancelled) setChannelsError("Não foi possível carregar seus canais. Feche e tente de novo.");
      });
    return () => {
      cancelled = true;
    };
  }, [authenticated]);

  const channel = channels?.find((item) => item.id === channelId) ?? null;
  const defaultCaption = channel?.defaultCaption?.caption?.trim() ?? "";

  const onHandlePointerDown = (event: React.PointerEvent) => {
    dragStart.current = event.clientY;
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const onHandlePointerMove = (event: React.PointerEvent) => {
    if (dragStart.current === null) return;
    setDragY(Math.max(0, event.clientY - dragStart.current));
  };
  const onHandlePointerUp = () => {
    if (dragStart.current === null) return;
    dragStart.current = null;
    if (dragY > DRAG_CLOSE_THRESHOLD) close();
    else setDragY(0);
  };

  const sheetTransform = closing || !entered ? "translateY(100%)" : `translateY(${dragY}px)`;

  return (
    <div className="absolute inset-0 z-50 flex items-end justify-center" role="dialog" aria-modal="true" aria-label="Novo post">
      <button
        type="button"
        aria-label="Fechar novo post"
        onClick={close}
        className={`absolute inset-0 bg-black/45 transition-opacity duration-300 ${
          entered && !closing ? "opacity-100" : "opacity-0"
        }`}
      />
      <div
        className="relative flex h-[75dvh] max-h-[75%] w-full flex-col rounded-t-[2rem] bg-[var(--surface)] shadow-2xl"
        style={{
          transform: sheetTransform,
          transition: dragStart.current !== null ? "none" : `transform ${CLOSE_ANIMATION_MS}ms ease-out`,
        }}
      >
        {/* Alça de arrastar para fechar */}
        <div
          className="flex shrink-0 cursor-grab touch-none justify-center pb-1 pt-3 active:cursor-grabbing"
          onPointerDown={onHandlePointerDown}
          onPointerMove={onHandlePointerMove}
          onPointerUp={onHandlePointerUp}
          onPointerCancel={onHandlePointerUp}
          aria-hidden="true"
        >
          <span className="h-1.5 w-12 rounded-full bg-[var(--border)]" />
        </div>

        <div className="flex shrink-0 items-center gap-3 px-5 pb-3">
          <h2 className="min-w-0 flex-1 truncate text-lg font-black text-[var(--text)]">Novo post</h2>
          <button
            type="button"
            onClick={close}
            aria-label="Fechar"
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--text)]"
          >
            <X size={20} />
          </button>
        </div>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 pb-4">
          {!authenticated && (
            <p className="rounded-2xl bg-[var(--surface-soft)] px-4 py-3 text-sm font-bold text-[var(--dim)]">
              Abra a dashboard pelo Telegram e selecione um canal para fazer um post.
            </p>
          )}

          {authenticated && channelsError && (
            <p role="alert" className="rounded-2xl bg-[var(--error-bg)] px-4 py-3 text-sm font-bold text-[var(--error-text)]">
              {channelsError}
            </p>
          )}

          {authenticated && !channelsError && channels !== null && channels.length === 0 && (
            <p className="rounded-2xl bg-[var(--surface-soft)] px-4 py-3 text-sm font-bold text-[var(--dim)]">
              Você ainda não tem canais conectados. Conecte um canal pelo bot para fazer posts por aqui.
            </p>
          )}

          {authenticated && channels !== null && channels.length > 0 && (
            <label className="flex flex-col gap-1.5">
              <span className="text-sm font-extrabold text-[var(--text)]">Canal</span>
              <select
                value={channelId ?? ""}
                onChange={(event) => setChannelId(event.target.value ? Number(event.target.value) : null)}
                className="min-h-[52px] w-full rounded-2xl bg-[var(--surface-soft)] px-4 font-bold text-[var(--text)] outline-none focus:ring-2 focus:ring-[var(--accent)]"
              >
                <option value="" disabled>
                  Selecione um canal
                </option>
                {channels.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.title || `Canal ${item.id}`}
                  </option>
                ))}
              </select>
            </label>
          )}

          <label className="flex flex-col gap-1.5">
            <span className="text-sm font-extrabold text-[var(--text)]">Texto do post</span>
            <textarea
              ref={textareaRef}
              value={text}
              onChange={(event) => setText(event.target.value.slice(0, MAX_TEXT))}
              rows={5}
              placeholder="Escreva o post para o canal…"
              className="w-full resize-none rounded-2xl bg-[var(--surface-soft)] px-4 py-3 font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
            />
            <span className="self-end text-xs font-bold text-[var(--dim)]">
              {text.length}/{MAX_TEXT}
            </span>
          </label>

          <div className="flex flex-col gap-1.5">
            <span className="text-sm font-extrabold text-[var(--text)]">Prévia</span>
            <div className="rounded-2xl bg-[var(--surface-soft)] p-4">
              <p className="truncate text-sm font-black text-[var(--accent)]">
                {channel ? channel.title || `Canal ${channel.id}` : "Seu canal"}
              </p>
              <p className="mt-1 whitespace-pre-wrap break-words text-sm font-semibold text-[var(--text)]">
                {text.trim() || <span className="text-[var(--dim)]">O texto do post aparece aqui.</span>}
              </p>
              {defaultCaption && (
                <p className="mt-2 whitespace-pre-wrap break-words border-t border-[var(--border)] pt-2 text-sm font-semibold text-[var(--dim)]">
                  {defaultCaption}
                </p>
              )}
            </div>
          </div>

          <p className="rounded-2xl bg-[var(--surface-soft)] px-4 py-3 text-sm font-bold text-[var(--dim)]">
            A publicação direta pela dashboard entra no próximo passo. Por enquanto, monte o post aqui e
            publique pelo bot.
          </p>
        </div>

        <div className="flex shrink-0 gap-3 px-5 pb-safe">
          <div className="mb-4 flex w-full gap-3">
            <button
              type="button"
              onClick={close}
              className="min-h-[52px] flex-1 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)]"
            >
              Cancelar
            </button>
            <button
              type="button"
              disabled
              aria-disabled="true"
              title="Publicação direta entra no próximo passo"
              className="flex min-h-[52px] flex-1 items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] opacity-40"
            >
              <Send size={18} />
              Publicar
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
