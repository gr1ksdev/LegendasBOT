import { useEffect, useState } from "react";
import { AlertTriangle, Check, Info, X } from "lucide-react";

/* Toasts da dashboard: confirmações e erros de ação aparecem no
 * canto superior direito e somem sozinhos, em vez de banners no
 * meio da tela. Estado persistente (erro de carregamento com
 * "tentar de novo", validação de campo, conta bloqueada) continua
 * na tela, onde a pessoa precisa agir.
 *
 * Uso de qualquer lugar, sem contexto:
 *   toast.success("Legenda padrão salva.")
 *   toast.error("Erro ao salvar…")
 *   toast.warning("…") / toast.info("…")
 * O <Toaster /> fica montado uma vez, dentro da casca do app. */

export type ToastKind = "success" | "error" | "warning" | "info";

interface ToastItem {
  id: number;
  kind: ToastKind;
  text: string;
  leaving: boolean;
}

const MAX_TOASTS = 3;
const LEAVE_MS = 220;
const DURATION_MS: Record<ToastKind, number> = {
  success: 3500,
  info: 3500,
  warning: 4500,
  error: 5000,
};

let items: ToastItem[] = [];
let nextId = 1;
const listeners = new Set<() => void>();
const timers = new Map<number, number>();

function emit() {
  for (const listener of listeners) listener();
}

function scheduleDismiss(id: number, kind: ToastKind) {
  window.clearTimeout(timers.get(id));
  timers.set(id, window.setTimeout(() => dismiss(id), DURATION_MS[kind]));
}

function dismiss(id: number) {
  const item = items.find((t) => t.id === id);
  if (!item || item.leaving) return;
  window.clearTimeout(timers.get(id));
  timers.delete(id);
  items = items.map((t) => (t.id === id ? { ...t, leaving: true } : t));
  emit();
  window.setTimeout(() => {
    items = items.filter((t) => t.id !== id);
    emit();
  }, LEAVE_MS);
}

function show(kind: ToastKind, text: string) {
  const message = text.trim();
  if (!message) return;
  // Repetir a mesma mensagem não empilha: só renova o tempo dela.
  const existing = items.find((t) => !t.leaving && t.kind === kind && t.text === message);
  if (existing) {
    scheduleDismiss(existing.id, kind);
    return;
  }
  const item: ToastItem = { id: nextId++, kind, text: message, leaving: false };
  items = [...items, item];
  // No máximo 3 visíveis: o mais antigo sai na hora.
  const visible = items.filter((t) => !t.leaving);
  if (visible.length > MAX_TOASTS) {
    const oldest = visible[0];
    window.clearTimeout(timers.get(oldest.id));
    timers.delete(oldest.id);
    items = items.filter((t) => t.id !== oldest.id);
  }
  scheduleDismiss(item.id, kind);
  emit();
}

export const toast = {
  success: (text: string) => show("success", text),
  error: (text: string) => show("error", text),
  warning: (text: string) => show("warning", text),
  info: (text: string) => show("info", text),
};

const KIND_STYLE: Record<
  ToastKind,
  { icon: typeof Check; bg: string; text: string; accent: string }
> = {
  success: {
    icon: Check,
    bg: "var(--success-bg)",
    text: "var(--success-text)",
    accent: "var(--success-accent)",
  },
  error: {
    icon: X,
    bg: "var(--error-bg)",
    text: "var(--error-text)",
    accent: "var(--error-accent)",
  },
  warning: {
    icon: AlertTriangle,
    bg: "var(--warning-bg)",
    text: "var(--warning-text)",
    accent: "var(--warning-accent)",
  },
  info: {
    icon: Info,
    bg: "var(--info-bg)",
    text: "var(--info-text)",
    accent: "var(--info-accent)",
  },
};

/** Canto superior direito da casca do app, acima das janelas. */
export function Toaster() {
  const [, setVersion] = useState(0);

  useEffect(() => {
    const listener = () => setVersion((v) => v + 1);
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  }, []);

  if (items.length === 0) return null;

  return (
    <div
      className="pointer-events-none absolute right-4 z-[70] flex max-w-[min(300px,calc(100%-2rem))] flex-col items-end gap-2"
      style={{ top: "calc(env(safe-area-inset-top) + 3rem)" }}
    >
      {items.map((item) => {
        const style = KIND_STYLE[item.kind];
        const Icon = style.icon;
        return (
          <div
            key={item.id}
            role={item.kind === "error" || item.kind === "warning" ? "alert" : "status"}
            className={`toast-item pointer-events-auto flex w-auto max-w-full items-center gap-2 rounded-2xl py-2.5 pl-3 pr-1.5 shadow-xl ring-1 ring-black/10 ${
              item.leaving ? "toast-leaving" : ""
            }`}
            style={{ background: style.bg, color: style.text }}
          >
            <span
              aria-hidden="true"
              className="flex h-[22px] w-[22px] shrink-0 items-center justify-center rounded-full text-white"
              style={{ background: style.accent }}
            >
              <Icon size={14} strokeWidth={3} />
            </span>
            <p className="min-w-0 flex-1 text-center text-[15px] font-semibold leading-snug">
              {item.text}
            </p>
            <button
              type="button"
              onClick={() => dismiss(item.id)}
              aria-label="Fechar aviso"
              className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full active:scale-95"
              style={{ color: style.text }}
            >
              <X size={16} />
            </button>
          </div>
        );
      })}
    </div>
  );
}
