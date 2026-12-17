import { useState } from "react";
import { ChevronLeft, Copy, Lock, Search, X } from "lucide-react";
import type { Channel, User } from "../types.generated";
import { BottomSheet } from "./BottomSheet";
import { toast } from "./Toast";

/* Peças compartilhadas do Painel Admin, transplantadas do mock
 * aprovado (classes adm-* no theme.css): cabeçalho com voltar,
 * selo só owner, badges, busca+chips, avatar, copiar ID, switch,
 * confirmações (simples e forte digitando LIMPAR). */

export function userName(user: Pick<User, "first_name" | "last_name">): string {
  return [user.first_name, user.last_name].filter(Boolean).join(" ").trim() || "Usuário";
}

export function channelUsernameOf(channel: Pick<Channel, "inviteUrl">): string {
  const match = channel.inviteUrl?.match(/t\.me\/([A-Za-z][A-Za-z0-9_]{3,})/);
  return match ? `@${match[1]}` : "";
}

export function isNewUser(user: Pick<User, "created_at">): boolean {
  const created = new Date(user.created_at).getTime();
  return Number.isFinite(created) && Date.now() - created < 7 * 24 * 60 * 60 * 1000;
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  const today = new Date();
  const yesterday = new Date(today.getTime() - 24 * 60 * 60 * 1000);
  const time = date.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  if (date.toDateString() === today.toDateString()) return `Hoje, ${time}`;
  if (date.toDateString() === yesterday.toDateString()) return `Ontem, ${time}`;
  return `${date.toLocaleDateString("pt-BR")}, ${time}`;
}

export function formatDate(iso?: string | null): string {
  if (!iso) return "—";
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleDateString("pt-BR");
}

export function formatBytes(bytes?: number | null): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes)) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1).replace(".", ",")} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1).replace(".", ",")} MB`;
}

export async function copyText(text: string, message = "Copiado"): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(message);
  } catch {
    toast.error("Não foi possível copiar.");
  }
}

export function OwnerBadge() {
  return (
    <span className="adm-owner">
      <Lock size={11} aria-hidden /> só owner
    </span>
  );
}

export function AdminHead({
  title,
  sub,
  onBack,
  ownerOnly = false,
}: {
  title: string;
  sub?: string;
  onBack: () => void;
  ownerOnly?: boolean;
}) {
  return (
    <>
      <button type="button" onClick={onBack} className="ag-back">
        <ChevronLeft size={20} /> Painel Admin
      </button>
      <div className="ag-head">
        <div>
          <h2 className="text-lg font-black text-[var(--text)]">
            {title} {ownerOnly && <OwnerBadge />}
          </h2>
          {sub && (
            <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">{sub}</p>
          )}
        </div>
      </div>
    </>
  );
}

export function AdmBadge({
  kind,
  children,
}: {
  kind?: "ok" | "err" | "warn" | "info";
  children: React.ReactNode;
}) {
  return <span className={`adm-badge${kind ? ` adm-badge-${kind}` : ""}`}>{children}</span>;
}

export function AdmAvatar({ name, photoUrl, size = 44 }: { name: string; photoUrl?: string; size?: number }) {
  const [failed, setFailed] = useState(false);
  const initial = Array.from((name || "?").trim())[0]?.toLocaleUpperCase("pt-BR") || "?";
  return (
    <span className="adm-avatar" style={{ width: size, height: size, fontSize: Math.round(size * 0.4) }} aria-hidden>
      {photoUrl && !failed ? (
        <img
          src={photoUrl}
          alt=""
          className="h-full w-full rounded-full object-cover"
          onError={() => setFailed(true)}
        />
      ) : (
        initial
      )}
    </span>
  );
}

export function CopyId({ id, label }: { id: number | string; label: string }) {
  return (
    <button
      type="button"
      className="adm-id"
      aria-label={`Copiar ID ${label}`}
      onClick={(e) => {
        e.stopPropagation();
        void copyText(String(id), "ID copiado");
      }}
    >
      <Copy size={12} aria-hidden /> {id}
    </button>
  );
}

export function SearchChips<T extends string>({
  query,
  onQuery,
  placeholder,
  searchLabel,
  chips,
  chip,
  onChip,
  chipsLabel,
}: {
  query: string;
  onQuery: (value: string) => void;
  placeholder: string;
  searchLabel: string;
  chips: { id: T; label: string }[];
  chip: T;
  onChip: (id: T) => void;
  chipsLabel: string;
}) {
  return (
    <div className="adm-sticky">
      <label className="adm-search">
        <Search size={19} aria-hidden />
        <input
          type="search"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          placeholder={placeholder}
          aria-label={searchLabel}
          autoComplete="off"
        />
        {query && (
          <button type="button" aria-label="Limpar busca" onClick={() => onQuery("")}>
            <X size={18} />
          </button>
        )}
      </label>
      <div className="adm-chips" role="radiogroup" aria-label={chipsLabel}>
        {chips.map((item) => (
          <button
            key={item.id}
            type="button"
            role="radio"
            aria-checked={chip === item.id}
            className="adm-chip"
            onClick={() => onChip(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
    </div>
  );
}

export function AdmSwitch({
  label,
  desc,
  checked,
  onChange,
  disabled = false,
}: {
  label: string;
  desc?: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <div className={`flex items-center gap-3 ${disabled ? "adm-disabled" : ""}`}>
      <span className="min-w-0 flex-1">
        <span className="block font-extrabold leading-snug text-[var(--text)]">{label}</span>
        {desc && (
          <span className="mt-0.5 block text-sm font-semibold leading-snug text-[var(--dim)]">{desc}</span>
        )}
      </span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={`relative h-8 w-[52px] shrink-0 rounded-full transition-colors disabled:opacity-50 ${
          checked ? "bg-[var(--accent)]" : "bg-[var(--border)]"
        }`}
      >
        <span
          aria-hidden
          className={`absolute top-1 h-6 w-6 rounded-full bg-white shadow transition-all ${
            checked ? "left-[24px]" : "left-1"
          }`}
        />
      </button>
    </div>
  );
}

export function AdmEmpty({ title, text }: { title: string; text: string }) {
  return (
    <div className="adm-empty">
      <p className="adm-empty-title">{title}</p>
      <p className="adm-empty-text">{text}</p>
    </div>
  );
}

export interface ConfirmState {
  title: string;
  text: string;
  confirmLabel: string;
  danger?: boolean;
  /** Confirmação forte: exige digitar LIMPAR. */
  typeToConfirm?: boolean;
  onConfirm: () => void | Promise<void>;
}

/** Janela de confirmação 80% (BottomSheet), igual às do mock. */
export function ConfirmSheet({ state, onClose }: { state: ConfirmState; onClose: () => void }) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const canConfirm = !state.typeToConfirm || typed.trim() === "LIMPAR";
  return (
    <BottomSheet
      ariaLabel={state.title}
      title={state.title}
      onClose={onClose}
      footer={
        <div className="adm-grid2">
          <button type="button" className="adm-btn-soft" onClick={onClose} disabled={busy}>
            Cancelar
          </button>
          <button
            type="button"
            className={`adm-btn ${state.danger ? "adm-btn-danger-solid" : ""}`}
            disabled={!canConfirm || busy}
            onClick={async () => {
              setBusy(true);
              try {
                await state.onConfirm();
                onClose();
              } finally {
                setBusy(false);
              }
            }}
          >
            {busy ? "Aguarde…" : state.confirmLabel}
          </button>
        </div>
      }
    >
      <div role="alertdialog" aria-label={state.title}>
        <p className="text-sm font-semibold leading-relaxed text-[var(--dim)]">{state.text}</p>
        {state.typeToConfirm && (
          <div className="adm-confirm" style={{ marginTop: 14 }}>
            <p className="adm-confirm-title">Digite LIMPAR para confirmar</p>
            <p className="adm-confirm-text">Isso não pode ser desfeito.</p>
            <input
              className="adm-input"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              aria-label="Digite LIMPAR para confirmar"
              autoComplete="off"
              autoCapitalize="characters"
            />
          </div>
        )}
      </div>
    </BottomSheet>
  );
}
