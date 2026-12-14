import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";

/* Janela de novo post, aberta pelo botão "+" azul do footer.
 * Por enquanto é só a casca vazia, pronta para montar depois:
 * no mobile abre em tela cheia; no PC, bottom sheet com 80% da
 * altura do shell. Sem autofocus — abrir não puxa o teclado. */

const CLOSE_ANIMATION_MS = 260;
const DRAG_CLOSE_THRESHOLD = 90;

interface Props {
  onClose: () => void;
}

export function PostComposerSheet({ onClose }: Props) {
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
    <div className="absolute inset-0 z-50 flex items-end justify-center" role="dialog" aria-modal="true" aria-label="Novo post">
      <button
        type="button"
        aria-label="Fechar novo post"
        onClick={close}
        className={`absolute inset-0 bg-black/45 transition-opacity duration-300 ${
          entered && !closing ? "opacity-100" : "opacity-0"
        }`}
      />
      {/* Mobile: tela cheia (100dvh). PC (sm+): 80% da altura do shell. */}
      <div
        className="relative flex h-dvh max-h-full w-full flex-col bg-[var(--surface)] shadow-2xl sm:h-[80%] sm:rounded-t-[2rem]"
        style={{
          transform: sheetTransform,
          transition: dragStart.current !== null ? "none" : `transform ${CLOSE_ANIMATION_MS}ms ease-out`,
        }}
      >
        {/* Alça de arrastar para fechar */}
        <div
          className="flex shrink-0 cursor-grab touch-none justify-center pb-1 pt-safe active:cursor-grabbing sm:pt-3"
          onPointerDown={onHandlePointerDown}
          onPointerMove={onHandlePointerMove}
          onPointerUp={onHandlePointerUp}
          onPointerCancel={onHandlePointerUp}
          aria-hidden="true"
        >
          <span className="mt-3 h-1.5 w-12 rounded-full bg-[var(--border)] sm:mt-0" />
        </div>

        <div className="flex shrink-0 items-center justify-end px-5 pb-3">
          <button
            type="button"
            onClick={close}
            aria-label="Fechar"
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--text)]"
          >
            <X size={20} />
          </button>
        </div>

        {/* Casca limpa por enquanto — o conteúdo do post entra depois. */}
        <div className="min-h-0 flex-1" />
      </div>
    </div>
  );
}
