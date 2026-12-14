import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";

/* Janela que sobe de baixo pra cima, igual à do botão "+" azul:
 * bottom sheet com 80% da tela no mobile e no PC, alça de arrastar,
 * fecha tocando fora, no X, com Esc ou arrastando pra baixo.
 * Sem autofocus — abrir nunca puxa o teclado. */

const CLOSE_ANIMATION_MS = 260;
const DRAG_CLOSE_THRESHOLD = 90;

interface Props {
  ariaLabel: string;
  /** Título opcional no topo; sem título, só o X no canto direito. */
  title?: string;
  subtitle?: string;
  onClose: () => void;
  /** Ações fixas embaixo (ex.: Cancelar/Salvar), fora da rolagem. */
  footer?: React.ReactNode;
  children?: React.ReactNode;
}

export function BottomSheet({ ariaLabel, title, subtitle, onClose, footer, children }: Props) {
  const [entered, setEntered] = useState(false);
  const [closing, setClosing] = useState(false);
  const [dragY, setDragY] = useState(0);
  const dragStart = useRef<number | null>(null);
  const closeTimer = useRef<number | undefined>(undefined);

  const close = () => {
    if (closing) return;
    setClosing(true);
    closeTimer.current = window.setTimeout(onClose, CLOSE_ANIMATION_MS);
  };

  // Animação de entrada + Esc fecha. Nenhum foco automático aqui:
  // abrir a janela não pode abrir o teclado no celular.
  useEffect(() => {
    const frame = requestAnimationFrame(() => setEntered(true));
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
    <div className="absolute inset-0 z-50 flex items-end justify-center" role="dialog" aria-modal="true" aria-label={ariaLabel}>
      <button
        type="button"
        aria-label={`Fechar ${ariaLabel.toLowerCase()}`}
        onClick={close}
        className={`absolute inset-0 bg-black/45 transition-opacity duration-300 ${
          entered && !closing ? "opacity-100" : "opacity-0"
        }`}
      />
      {/* 80% da tela no mobile e no PC, com o fundo escurecido visível em cima. */}
      <div
        className="relative flex h-[80dvh] max-h-[80%] w-full flex-col rounded-t-[2rem] bg-[var(--surface)] shadow-2xl"
        style={{
          transform: sheetTransform,
          transition: dragStart.current !== null ? "none" : `transform ${CLOSE_ANIMATION_MS}ms ease-out`,
        }}
      >
        {/* Alça de arrastar para fechar */}
        <div
          className="flex shrink-0 cursor-grab touch-none justify-center pb-2 pt-3.5 active:cursor-grabbing"
          onPointerDown={onHandlePointerDown}
          onPointerMove={onHandlePointerMove}
          onPointerUp={onHandlePointerUp}
          onPointerCancel={onHandlePointerUp}
          aria-hidden="true"
        >
          <span className="h-1.5 w-12 rounded-full bg-[var(--border)]" />
        </div>

        <div className="flex shrink-0 items-start gap-4 px-6 pb-2">
          <div className="min-w-0 flex-1">
            {title && <h3 className="text-xl font-black leading-snug text-[var(--text)]">{title}</h3>}
            {subtitle && (
              <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">{subtitle}</p>
            )}
          </div>
          <button
            type="button"
            onClick={close}
            aria-label="Fechar"
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--text)] active:scale-95"
          >
            <X size={20} />
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-6 pb-6 pt-4">{children}</div>

        {footer && <div className="shrink-0 px-6 pb-6 pt-4">{footer}</div>}
      </div>
    </div>
  );
}
