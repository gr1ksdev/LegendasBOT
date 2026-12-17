import { ChevronRight, Shield } from "lucide-react";

/* Entrada do Painel Admin separada do painel em si: o App importa
 * isto no bundle principal e o AdminPage (broadcast, monitoramento,
 * config...) só baixa quando um admin/owner abre o painel. */

export type AdminSection =
  | "geral"
  | "usuarios"
  | "canais"
  | "broadcast"
  | "auditoria"
  | "monitoramento"
  | "config";

const TAB_TO_SECTION: Record<string, AdminSection> = {
  overview: "geral",
  geral: "geral",
  users: "usuarios",
  usuarios: "usuarios",
  channels: "canais",
  canais: "canais",
  notice: "broadcast",
  broadcast: "broadcast",
  config: "config",
  audit: "auditoria",
  auditoria: "auditoria",
  logs: "monitoramento",
  monitoramento: "monitoramento",
};

export function sectionFromTab(tab: string | null): AdminSection | null {
  if (!tab) return null;
  return TAB_TO_SECTION[tab] ?? null;
}

export function AdminEntryCard({ onOpen }: { onOpen: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpen}
      aria-label="Painel Admin"
      className="adm-entry flex w-full items-center gap-2.5 rounded-[var(--radius)] bg-[var(--surface)] text-left shadow-sm active:scale-[0.99]"
    >
      <span className="adm-entry-icon flex shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
        <Shield size={20} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2 whitespace-nowrap font-extrabold leading-snug text-[var(--text)]">
          Painel Admin
          <span className="adm-owner">só admin/owner</span>
        </span>
        <span className="block truncate text-sm font-semibold text-[var(--dim)]">
          Usuários, canais e broadcast
        </span>
      </span>
      <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
    </button>
  );
}

