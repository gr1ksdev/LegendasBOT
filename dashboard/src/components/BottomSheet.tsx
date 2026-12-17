import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";

/* Janela que sobe de baixo pra cima, igual à do botão "+" azul:
 * abre com 80% da tela no mobile e no PC, sem autofocus (abrir
 * nunca puxa o teclado). Redimensionável arrastando a alça/topo:
 * segue o dedo entre 45% e 98%, soltar encaixa no mínimo (45%),
 * 80% ou quase tela cheia (98%); arrastar além do mínimo desliza
 * pra fechar (translate + fundo clareando) e soltar fecha.
 * Fecha também tocando fora, no X ou com Esc. As ações do rodapé
 * ficam fixas e visíveis em qualquer altura; o conteúdo rola. */

const CLOSE_ANIMATION_MS = 260;
const MIN_PCT = 45;
const DEFAULT_PCT = 80;
const MAX_PCT = 98;
const SNAP_POINTS = [MIN_PCT, DEFAULT_PCT, MAX_PCT];
/** Além do mínimo, soltar depois desse deslize fecha a janela. */
const CLOSE_TRANSLATE_PX = 90;

interface Props {
  ariaLabel: string;
  /** Título opcional no topo; sem título, só o X no canto direito. */
  title?: string;
  subtitle?: string;
  onClose: () => void;
  /** Ações fixas embaixo (ex.: Cancelar/Salvar), fora da rolagem. */
  footer?: React.ReactNode;
  /** Mudou, a rolagem do conteúdo volta pro topo (troca de passo). */
  resetScrollKey?: string;
  /** Janela menor, com altura automática pelo conteúdo (~55% num
   * passo de sucesso), sem redimensionar arrastando. */
  compact?: boolean;
  children?: React.ReactNode;
}

/* Pilha de janelas abertas: Esc e Tab só valem na do topo —
 * janela de confirmação sobre outra não fecha as duas. */
const sheetStack: symbol[] = [];

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

interface DragState {
  pointerId: number;
  startY: number;
  startPct: number;
  containerHeight: number;
}

export function BottomSheet({ ariaLabel, title, subtitle, onClose, footer, resetScrollKey, compact = false, children }: Props) {
  const [entered, setEntered] = useState(false);
  const [closing, setClosing] = useState(false);
  const [heightPct, setHeightPct] = useState(DEFAULT_PCT);
  const [translateY, setTranslateY] = useState(0);
  const [dragging, setDragging] = useState(false);
  const dragRef = useRef<DragState | null>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const closeTimer = useRef<number | undefined>(undefined);
  const closingRef = useRef(false);
  const sheetIdRef = useRef<symbol | null>(null);
  if (!sheetIdRef.current) sheetIdRef.current = Symbol("bottom-sheet");
  const previouslyFocusedRef = useRef<Element | null>(null);

  const close = () => {
    if (closingRef.current) return;
    closingRef.current = true;
    setClosing(true);
    closeTimer.current = window.setTimeout(onClose, CLOSE_ANIMATION_MS);
  };

  // Animação de entrada, Esc só na janela do topo e foco preso
  // nela (Tab circula). O foco vai pro contêiner da janela, nunca
  // pra um campo: abrir não pode puxar o teclado no celular. Ao
  // fechar, o foco volta pra quem abriu.
  useEffect(() => {
    const id = sheetIdRef.current!;
    sheetStack.push(id);
    previouslyFocusedRef.current = document.activeElement;
    const frame = requestAnimationFrame(() => {
      setEntered(true);
      rootRef.current?.focus({ preventScroll: true });
    });
    const isTop = () => sheetStack[sheetStack.length - 1] === id;
    const onKey = (event: KeyboardEvent) => {
      if (!isTop()) return;
      if (event.key === "Escape") {
        event.preventDefault();
        close();
        return;
      }
      if (event.key !== "Tab") return;
      const root = rootRef.current;
      if (!root) return;
      const focusable = [...root.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
        (el) => el.offsetParent !== null || el === document.activeElement,
      );
      if (focusable.length === 0) {
        event.preventDefault();
        root.focus({ preventScroll: true });
        return;
      }
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement as HTMLElement | null;
      if (event.shiftKey && (active === first || !root.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (active === last || !root.contains(active))) {
        event.preventDefault();
        first.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("keydown", onKey);
      window.clearTimeout(closeTimer.current);
      const index = sheetStack.indexOf(id);
      if (index >= 0) sheetStack.splice(index, 1);
      const previous = previouslyFocusedRef.current;
      if (previous instanceof HTMLElement && document.contains(previous)) {
        previous.focus({ preventScroll: true });
      }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    contentRef.current?.scrollTo({ top: 0 });
  }, [resetScrollKey]);

  const onDragPointerDown = (event: React.PointerEvent) => {
    if (closingRef.current || compact || dragRef.current) return;
    if (event.pointerType === "mouse" && event.button !== 0) return;
    dragRef.current = {
      pointerId: event.pointerId,
      startY: event.clientY,
      startPct: heightPct,
      containerHeight: rootRef.current?.clientHeight || window.innerHeight,
    };
    setDragging(true);
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const onDragPointerMove = (event: React.PointerEvent) => {
    const drag = dragRef.current;
    if (!drag || event.pointerId !== drag.pointerId) return;
    const deltaPct = ((drag.startY - event.clientY) / drag.containerHeight) * 100;
    const rawPct = drag.startPct + deltaPct;
    if (rawPct < MIN_PCT) {
      // Além do mínimo: altura trava no mínimo e a janela desliza
      // pra baixo seguindo o dedo (soltar longe fecha).
      setHeightPct(MIN_PCT);
      setTranslateY(((MIN_PCT - rawPct) / 100) * drag.containerHeight);
    } else {
      setHeightPct(Math.min(MAX_PCT, rawPct));
      setTranslateY(0);
    }
  };

  const onDragPointerEnd = (event: React.PointerEvent) => {
    const drag = dragRef.current;
    if (!drag || event.pointerId !== drag.pointerId) return;
    dragRef.current = null;
    setDragging(false);
    if (translateY > CLOSE_TRANSLATE_PX) {
      close();
      return;
    }
    setTranslateY(0);
    // Encaixe no ponto mais próximo: mínimo, 80% ou quase tela cheia.
    setHeightPct((current) =>
      SNAP_POINTS.reduce((best, point) =>
        Math.abs(point - current) < Math.abs(best - current) ? point : best,
      ),
    );
  };

  const sheetTransform =
    closing || !entered ? "translateY(100%)" : `translateY(${translateY}px)`;
  // Fundo clareia conforme a janela desliza pra fechar.
  const backdropAlpha =
    entered && !closing ? Math.max(0, 0.45 * (1 - translateY / 320)) : 0;

  const dragHandlers = {
    onPointerDown: onDragPointerDown,
    onPointerMove: onDragPointerMove,
    onPointerUp: onDragPointerEnd,
    onPointerCancel: onDragPointerEnd,
  };

  return (
    <div
      ref={rootRef}
      tabIndex={-1}
      className="absolute inset-0 z-50 flex items-end justify-center outline-none"
      role="dialog"
      aria-modal="true"
      aria-label={ariaLabel}
    >
      <button
        type="button"
        aria-label={`Fechar ${ariaLabel.toLowerCase()}`}
        onClick={close}
        className="absolute inset-0"
        style={{
          backgroundColor: `rgba(0, 0, 0, ${backdropAlpha})`,
          transition: dragging ? "none" : "background-color 300ms ease",
        }}
      />
      <div
        className="bs-sheet relative flex w-full flex-col rounded-t-[2rem] bg-[var(--surface)] shadow-2xl"
        style={{
          height: compact ? "auto" : `${heightPct}%`,
          maxHeight: compact ? "92%" : undefined,
          transform: sheetTransform,
          transition: dragging
            ? "none"
            : `transform ${CLOSE_ANIMATION_MS}ms ease-out, height ${CLOSE_ANIMATION_MS}ms ease-out`,
        }}
      >
        {/* Alça de arrastar: redimensiona e, além do mínimo, fecha. */}
        <div
          className="flex shrink-0 cursor-grab touch-none select-none justify-center pb-2 pt-3.5 active:cursor-grabbing"
          {...dragHandlers}
          aria-hidden="true"
        >
          <span className="h-1.5 w-12 rounded-full bg-[var(--border)]" />
        </div>

        {/* Topo também arrasta (o X fica de fora). */}
        <div
          className="flex shrink-0 cursor-grab touch-none select-none items-start gap-4 px-6 pb-2 active:cursor-grabbing"
          {...dragHandlers}
        >
          <div className="min-w-0 flex-1">
            {title && <h3 className="text-xl font-black leading-snug text-[var(--text)]">{title}</h3>}
            {subtitle && (
              <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">{subtitle}</p>
            )}
          </div>
          <button
            type="button"
            onClick={close}
            onPointerDown={(event) => event.stopPropagation()}
            aria-label="Fechar"
            className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--text)] active:scale-95"
          >
            <X size={20} />
          </button>
        </div>

        <div
          ref={contentRef}
          className={`min-h-0 flex-1 overflow-y-auto overscroll-contain px-6 ${compact ? "pb-2 pt-1" : "pb-6 pt-4"}`}
        >
          {children}
        </div>

        {footer && (
          <div className={`shrink-0 px-6 pb-6 ${compact ? "pt-2" : "pt-4"}`}>{footer}</div>
        )}
      </div>
    </div>
  );
}
