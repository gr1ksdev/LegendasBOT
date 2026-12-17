import { useEffect, useState } from "react";
import {
  CalendarClock,
  Captions,
  ChevronLeft,
  ChevronRight,
  Copy,
  LayoutGrid,
  LogOut,
  Package,
  Settings,
  Smile,
} from "lucide-react";
import type { ChannelDTO } from "../types.generated";
import { nextChannelSchedule, type ScheduleDTO } from "../api/schedules";
import { fetchTemplates } from "../api/templates";
import { formatDateTimeShort } from "../lib/scheduleFormat";

/* Lista de canais + overview do canal, no padrão visual do app de
 * nutrição aprovado. Só dados reais da API — nada inventado. */

/** @username público a partir do inviteUrl (t.me/nome); links de
 * convite privados (t.me/+hash) não têm username. */
export function channelUsername(channel: ChannelDTO): string {
  const match = channel.inviteUrl?.match(/t\.me\/([A-Za-z][A-Za-z0-9_]{3,})/);
  return match ? `@${match[1]}` : "";
}

export function ChannelAvatar({
  channel,
  size = 56,
}: {
  channel: ChannelDTO;
  size?: number;
}) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [channel.id]);
  const initial = Array.from((channel.title || "?").trim())[0]?.toLocaleUpperCase("pt-BR") || "?";
  return (
    <div
      aria-hidden
      className="flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-[var(--surface-soft)] font-black text-[var(--accent)]"
      style={{ width: size, height: size, fontSize: size * 0.4 }}
    >
      {failed ? (
        initial
      ) : (
        <img
          src={`/api/channel/${channel.id}/photo`}
          alt=""
          className="h-full w-full object-cover"
          onError={() => setFailed(true)}
        />
      )}
    </div>
  );
}

function captionActive(channel: ChannelDTO): boolean {
  return Boolean(channel.defaultCaption?.caption?.trim());
}

export function ChannelsList({
  channels,
  loading,
  error,
  onRetry,
  onSelect,
}: {
  channels: ChannelDTO[];
  loading: boolean;
  error: string;
  onRetry: () => void;
  onSelect: (channel: ChannelDTO) => void;
}) {
  return (
    <section aria-label="Meus canais" className="flex flex-col gap-2.5">
      <div className="flex items-baseline justify-between">
        <h2 className="text-lg font-black text-[var(--text)]">Meus canais</h2>
        {!loading && !error && channels.length > 0 && (
          <span className="text-sm font-bold text-[var(--dim)]">
            {channels.length} {channels.length === 1 ? "canal" : "canais"}
          </span>
        )}
      </div>

      {loading && (
        <>
          {[0, 1, 2].map((i) => (
            <div key={i} className="h-[92px] animate-pulse rounded-[var(--radius)] bg-[var(--surface)] shadow-sm" />
          ))}
        </>
      )}

      {!loading && error && (
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
          <p role="alert" className="font-extrabold text-[var(--error-text)]">
            Não foi possível carregar seus canais.
          </p>
          <p className="mt-1 text-sm font-semibold text-[var(--dim)]">{error}</p>
          <button
            type="button"
            onClick={onRetry}
            className="mt-4 min-h-[48px] rounded-full bg-[var(--accent)] px-6 font-extrabold text-[var(--on-accent)]"
          >
            Tentar de novo
          </button>
        </div>
      )}

      {!loading && !error && channels.length === 0 && (
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
          <p className="font-extrabold text-[var(--text)]">Nenhum canal conectado ainda</p>
          <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            Adicione o bot como <strong className="text-[var(--text)]">administrador</strong> no seu
            canal do Telegram e envie uma mensagem lá — o canal aparece aqui automaticamente.
          </p>
        </div>
      )}

      {!loading &&
        !error &&
        channels.map((channel) => {
          const username = channelUsername(channel);
          const buttons = channel.buttons?.length ?? 0;
          return (
            <button
              key={channel.id}
              type="button"
              onClick={() => onSelect(channel)}
              className="flex w-full items-center gap-3.5 rounded-[var(--radius)] bg-[var(--surface)] p-4 text-left shadow-sm active:scale-[0.99]"
            >
              <ChannelAvatar channel={channel} />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-extrabold text-[var(--text)]">
                  {channel.title || "Canal sem nome"}
                </span>
                <span className="block truncate text-sm font-semibold text-[var(--dim)]">
                  {username || `ID ${channel.id}`}
                </span>
                <span className="mt-1.5 flex flex-wrap gap-1.5">
                  <Chip>{captionActive(channel) ? "Legenda ativa" : "Sem legenda padrão"}</Chip>
                  <Chip>
                    {buttons} {buttons === 1 ? "botão" : "botões"}
                  </Chip>
                </span>
              </span>
              <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
            </button>
          );
        })}
    </section>
  );
}

function Chip({ children }: { children: React.ReactNode }) {
  return (
    <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--dim)]">
      {children}
    </span>
  );
}

export function ChannelOverview({
  channel,
  schedules,
  loading,
  onBack,
  onShortcut,
  onOpenSchedules,
  onOpenTemplates,
  onDisconnect,
  disconnecting,
  isOwner = true,
}: {
  channel: ChannelDTO;
  schedules: ScheduleDTO[];
  loading: boolean;
  onBack: () => void;
  onShortcut: (tab: "legendas" | "botoes" | "config") => void;
  onOpenSchedules: () => void;
  onOpenTemplates: () => void;
  onDisconnect: () => void;
  disconnecting: boolean;
  /** Falso quando um admin abre canal de outro dono: sem ação
   * destrutiva de posse (desconectar) na tela. */
  isOwner?: boolean;
}) {
  const [confirming, setConfirming] = useState(false);
  const [tplCount, setTplCount] = useState<number | null>(null);
  const username = channelUsername(channel);
  const buttons = channel.buttons?.length ?? 0;
  // Próximo agendamento derivado da lista real do canal
  // (menor nextRunAt pendente); o atalho abre a tela Agendamentos.
  const nextSchedule = nextChannelSchedule(schedules, channel.id);
  const hasSchedules = schedules.some((item) => item.channelId === channel.id);

  useEffect(() => {
    const controller = new AbortController();
    fetchTemplates(controller.signal)
      .then((list) => setTplCount(list.length))
      .catch(() => {
        // Contagem é complementar: mantém "…" se a API falhar.
      });
    return () => controller.abort();
  }, []);

  const summaries = [
    {
      icon: Captions,
      label: "Legenda padrão",
      value: captionActive(channel) ? "Ativa" : "Desativada",
    },
    {
      icon: Package,
      label: "New Pack",
      value: channel.newPackCaption?.trim() ? "Ativo" : "Desativado",
    },
    {
      icon: LayoutGrid,
      label: "Botões",
      value: `${buttons} ${buttons === 1 ? "botão" : "botões"}`,
    },
    {
      icon: Smile,
      label: "Reações",
      value: channel.reactions?.trim()
        ? channel.reactions
        : channel.nativeReactionsEnabled
          ? "Nativas ativas"
          : "Desativadas",
    },
  ];

  // Atalhos no fim do overview, nessa ordem: abas do canal,
  // Próximo agendamento e Meus templates (mock aprovado).
  const shortcuts = [
    {
      icon: Captions,
      label: "Legendas",
      desc: "Legenda padrão e New Pack",
      onClick: () => onShortcut("legendas"),
    },
    {
      icon: LayoutGrid,
      label: "Botões",
      desc: "Adicionar e personalizar botões",
      onClick: () => onShortcut("botoes"),
    },
    {
      icon: Settings,
      label: "Configurações",
      desc: "Permissões e ajustes do canal",
      onClick: () => onShortcut("config"),
    },
    {
      icon: CalendarClock,
      label: nextSchedule ? "Próximo agendamento" : "Agendamentos",
      desc: nextSchedule
        ? formatDateTimeShort(new Date(nextSchedule.nextRunAt))
        : hasSchedules
          ? "Todos pausados"
          : "Nenhum agendamento",
      onClick: onOpenSchedules,
    },
    {
      icon: Copy,
      label: "Meus templates",
      desc:
        tplCount === null
          ? "…"
          : `${tplCount} ${tplCount === 1 ? "template" : "templates"} · use com !codigo`,
      onClick: onOpenTemplates,
    },
  ];

  return (
    <section aria-label="Overview do canal" className="flex flex-col gap-2.5">
      <button
        type="button"
        onClick={onBack}
        className="flex min-h-[44px] items-center gap-1 self-start font-extrabold text-[var(--accent)]"
      >
        <ChevronLeft size={20} /> Meus canais
      </button>

      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
        <div className="flex items-center gap-4">
          <ChannelAvatar channel={channel} size={72} />
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-xl font-black text-[var(--text)]">
              {channel.title || "Canal sem nome"}
            </h2>
            <p className="truncate text-sm font-semibold text-[var(--dim)]">
              {username || `ID ${channel.id}`}
            </p>
            <span className="mt-2 inline-block rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--accent)]">
              {loading ? "Atualizando…" : "Conectado"}
            </span>
          </div>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2.5">
        {summaries.map((item) => (
          <div key={item.label} className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
            <span className="flex h-11 w-11 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
              <item.icon size={21} />
            </span>
            <p className="mt-2.5 truncate font-extrabold text-[var(--text)]">{item.value}</p>
            <p className="text-sm font-semibold text-[var(--dim)]">{item.label}</p>
          </div>
        ))}
      </div>

      <div className="flex flex-col gap-2.5">
        {shortcuts.map((item) => (
          <button
            key={item.label}
            type="button"
            onClick={item.onClick}
            className="flex w-full items-center gap-3.5 rounded-[var(--radius)] bg-[var(--surface)] p-4 text-left shadow-sm active:scale-[0.99]"
          >
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
              <item.icon size={22} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block font-extrabold text-[var(--text)]">{item.label}</span>
              <span className="block truncate text-sm font-semibold text-[var(--dim)]">{item.desc}</span>
            </span>
            <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
          </button>
        ))}
      </div>

      {isOwner ? (
        <button
          type="button"
          onClick={() => setConfirming(true)}
          className="mt-2 flex min-h-[56px] w-full items-center justify-center gap-2 rounded-full bg-[var(--error-bg)] font-extrabold text-[var(--error-text)]"
        >
          <LogOut size={19} /> Desconectar canal
        </button>
      ) : (
        <p className="mt-2 rounded-[var(--radius)] bg-[var(--surface)] px-4 py-3 text-sm font-semibold leading-relaxed text-[var(--dim)] shadow-sm">
          Canal de outro usuário, aberto pelo Painel Admin. Desconectar e transferir
          posse só aparecem para o dono do canal.
        </p>
      )}

      {confirming && (
        <div
          role="alertdialog"
          aria-modal="true"
          aria-label="Confirmar desconexão do canal"
          className="fixed inset-0 z-50 flex items-end justify-center bg-black/50 p-4 sm:items-center"
          onClick={() => !disconnecting && setConfirming(false)}
        >
          <div
            className="w-full max-w-[400px] rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <p className="font-black text-[var(--text)]">Desconectar {channel.title || "este canal"}?</p>
            <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              O bot sai do canal e as configurações dele são apagadas. Isso não pode ser desfeito.
            </p>
            <div className="mt-5 grid grid-cols-2 gap-2">
              <button
                type="button"
                disabled={disconnecting}
                onClick={() => setConfirming(false)}
                className="min-h-[52px] rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)]"
              >
                Cancelar
              </button>
              <button
                type="button"
                disabled={disconnecting}
                onClick={onDisconnect}
                className="min-h-[52px] rounded-full bg-[var(--error-text)] font-extrabold text-white"
              >
                {disconnecting ? "Desconectando…" : "Desconectar"}
              </button>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
