import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  Ban,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Gauge,
  Loader2,
  Megaphone,
  ScanSearch,
  Send,
  Settings,
  Shield,
  TriangleAlert,
  Tv,
  UserPlus,
  Users,
  Wrench,
} from "lucide-react";
import {
  bulkDeleteChannels,
  fetchAdminOverview,
  fetchAuditCheckbot,
  fetchMonitoringSummary,
  toggleUserAdmin,
  toggleUserBlacklist,
  type AdminRole,
} from "../api/admin";
import type { AuditResult, Channel, User } from "../types.generated";
import { useSilentPolling } from "../lib/useSilentPolling";
import { AdminBroadcast, type BroadcastPreset } from "./AdminBroadcast";
import { AdminConfig } from "./AdminConfig";
import { AdminMonitoring } from "./AdminMonitoring";
import { BottomSheet } from "./BottomSheet";
import { isAbortError } from "../api/client";
import type { AdminSection } from "./AdminEntry";
import { toast } from "./Toast";
import {
  AdminHead,
  AdmAvatar,
  AdmBadge,
  AdmEmpty,
  ConfirmSheet,
  CopyId,
  OwnerBadge,
  SearchChips,
  channelUsernameOf,
  formatDate,
  isNewUser,
  userName,
  type ConfirmState,
} from "./adminShared";

/* Painel Admin da dashboard nova, fiel ao mock aprovado: entrada
 * na home só para admin/owner, menu de seções e telas internas no
 * mesmo padrão (margens 14px, cards, janelas 80%, toasts).
 * Rota /admin/dash?tab=overview|users|channels|notice|config|
 * audit|logs|monitoramento (&channelId= abre Canais expandido /
 * Monitoramento filtrado). Usuário comum não vê a entrada e a
 * rota volta pra home (App.tsx). Ações só do owner levam selo e
 * ficam desabilitadas para admin comum. Painel/visão geral com
 * polling silencioso de ~30s + refetch ao entrar na seção
 * (pausa com aba oculta e sheet aberto; erro mantém os dados e
 * sinaliza discreto). Configurações/Auditoria sem polling. */

export type UsersFilter = "todos" | "com" | "sem" | "admins" | "bloqueados" | "novos";

export function AdminPage({
  role,
  selfId,
  initialSection,
  initialChannelId,
  onBack,
  onOpenChannel,
}: {
  role: AdminRole;
  selfId: number | null;
  initialSection: AdminSection | null;
  initialChannelId: number | null;
  onBack: () => void;
  onOpenChannel: (channelId: number) => void;
}) {
  const isOwner = role === "owner";
  const [section, setSection] = useState<AdminSection | null>(initialSection);
  const [users, setUsers] = useState<User[]>([]);
  const [channels, setChannels] = useState<Channel[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  // null = contagem desconhecida (summary sem as filas): sem
  // selo/alerta, em vez de um 0 falso.
  const [deadTotal, setDeadTotal] = useState<number | null>(null);
  const [usersFilter, setUsersFilter] = useState<UsersFilter>("todos");
  const [selectedUserId, setSelectedUserId] = useState<number | null>(null);
  const [broadcastPreset, setBroadcastPreset] = useState<BroadcastPreset | null>(null);

  const [stale, setStale] = useState(false);
  const loadedRef = useRef(false);
  const loadAbortRef = useRef<AbortController | null>(null);
  // silent = polling/refetch ao entrar: sem spinner, erro mantém
  // usuários/canais na tela e acende o aviso discreto.
  const load = useCallback(async (silent = false) => {
    loadAbortRef.current?.abort();
    const controller = new AbortController();
    loadAbortRef.current = controller;
    if (!silent || !loadedRef.current) {
      setLoading(true);
      setError("");
    }
    try {
      const [overview, summary] = await Promise.all([
        fetchAdminOverview(controller.signal),
        // Contagem é complementar (alerta da visão geral/menu):
        // falhar nela não derruba o painel.
        fetchMonitoringSummary(controller.signal).catch(() => null),
      ]);
      if (controller.signal.aborted) return;
      setUsers(overview.users || []);
      setChannels(overview.channels || []);
      if (summary) {
        const deadBroadcast = summary.deadLettersBroadcast;
        const deadChannelPost = summary.deadLettersChannelPost;
        setDeadTotal(
          typeof deadBroadcast === "number" &&
            Number.isFinite(deadBroadcast) &&
            typeof deadChannelPost === "number" &&
            Number.isFinite(deadChannelPost)
            ? deadBroadcast + deadChannelPost
            : null,
        );
      }
      loadedRef.current = true;
      setStale(false);
      setError("");
    } catch (err) {
      if (!isAbortError(err)) {
        if (silent && loadedRef.current) setStale(true);
        else setError(err instanceof Error ? err.message : "Erro ao carregar o painel");
      }
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    return () => loadAbortRef.current?.abort();
  }, [load]);

  // Polling silencioso ~30s só no painel (menu) e na visão
  // geral; pausa com aba oculta (hook) e com sheet de usuário
  // aberto. Configurações/Auditoria (e as demais seções) não
  // têm polling — só o refetch ao entrar, no `go`.
  useSilentPolling(30_000, () => void load(true), {
    enabled: section === null || section === "geral",
    paused: selectedUserId !== null,
  });

  const go = useCallback((next: AdminSection | null, filter?: UsersFilter) => {
    if (filter) setUsersFilter(filter);
    if (next !== "broadcast") setBroadcastPreset(null);
    setSection(next);
    const tab = next
      ? {
          geral: "overview",
          usuarios: "users",
          canais: "channels",
          broadcast: "notice",
          auditoria: "audit",
          monitoramento: "monitoramento",
          config: "config",
        }[next]
      : null;
    window.history.pushState(null, "", tab ? `/admin/dash?tab=${tab}` : "/admin/dash");
    // Refetch silencioso ao entrar na seção (dados frescos sem
    // spinner); Configurações/Auditoria ficam de fora.
    if (next !== "config" && next !== "auditoria") void load(true);
  }, [load]);

  const patchUser = useCallback((userId: number, patch: Partial<User>) => {
    setUsers((prev) => prev.map((u) => (u.id === userId ? { ...u, ...patch } : u)));
  }, []);

  const selectedUser = users.find((u) => u.id === selectedUserId) ?? null;
  const blockedCount = users.filter((u) => u.is_blacklisted).length;

  const sections: {
    id: AdminSection;
    title: string;
    desc: string;
    icon: React.ReactNode;
    count?: string;
    alert?: boolean;
  }[] = [
    {
      id: "geral",
      title: "Visão geral",
      desc: "Métricas, saúde da base e alertas",
      icon: <Gauge size={21} />,
      count: blockedCount > 0 ? `${blockedCount} bloqueado${blockedCount === 1 ? "" : "s"}` : undefined,
      alert: blockedCount > 0,
    },
    {
      id: "usuarios",
      title: "Usuários",
      desc: "Buscar, promover admin e blacklist",
      icon: <Users size={21} />,
      count: users.length ? String(users.length) : undefined,
    },
    {
      id: "canais",
      title: "Canais",
      desc: "Todos os canais conectados ao bot",
      icon: <Tv size={21} />,
      count: channels.length ? String(channels.length) : undefined,
    },
    {
      id: "broadcast",
      title: "Broadcast",
      desc: "Enviar aviso para usuários e canais",
      icon: <Megaphone size={21} />,
    },
    {
      id: "auditoria",
      title: "Auditoria",
      desc: "Checkbot: varrer canais do bot legado",
      icon: <ScanSearch size={21} />,
    },
    {
      id: "monitoramento",
      title: "Monitoramento",
      desc: "Métricas, logs de canais e dead-letters",
      icon: <Activity size={21} />,
      count:
        deadTotal !== null && deadTotal > 0
          ? `${deadTotal} dead-letter${deadTotal === 1 ? "" : "s"}`
          : undefined,
      alert: deadTotal !== null && deadTotal > 0,
    },
    {
      id: "config",
      title: "Configurações",
      desc: "Sistema, alertas, backup e PostBuilder",
      icon: <Settings size={21} />,
    },
  ];

  let body: React.ReactNode;
  if (loading && section !== "config" && section !== "monitoramento") {
    body = (
      <section aria-label="Painel Admin" className="adm-sec">
        <button type="button" onClick={onBack} className="ag-back">
          <ChevronLeft size={20} /> Início
        </button>
        <div className="adm-empty">
          <Loader2 size={26} className="adm-spin" style={{ margin: "0 auto" }} aria-hidden />
          <p className="adm-empty-text">Carregando o painel…</p>
        </div>
      </section>
    );
  } else if (error && section !== "config" && section !== "monitoramento") {
    body = (
      <section aria-label="Painel Admin" className="adm-sec">
        <button type="button" onClick={onBack} className="ag-back">
          <ChevronLeft size={20} /> Início
        </button>
        <p className="adm-error-box">{error}</p>
        <button type="button" className="adm-btn" onClick={() => void load()}>
          Tentar de novo
        </button>
      </section>
    );
  } else if (section === "geral") {
    body = (
      <AdminOverviewSection
        users={users}
        channels={channels}
        deadTotal={deadTotal}
        stale={stale}
        selfId={selfId}
        isOwner={isOwner}
        go={go}
        onUser={setSelectedUserId}
      />
    );
  } else if (section === "usuarios") {
    body = (
      <AdminUsersSection
        users={users}
        selfId={selfId}
        isOwner={isOwner}
        filter={usersFilter}
        onFilter={setUsersFilter}
        onUser={setSelectedUserId}
        onBack={() => go(null)}
      />
    );
  } else if (section === "canais") {
    body = (
      <AdminChannelsSection
        channels={channels}
        users={users}
        initialChannelId={initialChannelId}
        onBack={() => go(null)}
        onOpenChannel={onOpenChannel}
      />
    );
  } else if (section === "broadcast") {
    body = (
      <AdminBroadcast
        users={users}
        channels={channels}
        preset={broadcastPreset}
        onBack={() => go(null)}
        onDone={() => go(null)}
      />
    );
  } else if (section === "auditoria") {
    body = (
      <AdminAuditSection
        users={users}
        onBack={() => go(null)}
        onCleaned={() => void load()}
      />
    );
  } else if (section === "monitoramento") {
    body = (
      <AdminMonitoring
        users={users}
        channels={channels}
        isOwner={isOwner}
        initialChannelId={initialChannelId}
        onBack={() => go(null)}
      />
    );
  } else if (section === "config") {
    body = (
      <AdminConfig
        isOwner={isOwner}
        onBack={() => go(null)}
        onGoMonitoring={() => go("monitoramento")}
        onOpenChannel={onOpenChannel}
      />
    );
  } else {
    body = (
      <section aria-label="Painel Admin" className="adm-sec">
        <button type="button" onClick={onBack} className="ag-back">
          <ChevronLeft size={20} /> Início
        </button>
        <div>
          <h2 className="text-lg font-black text-[var(--text)]">
            Painel Admin <span className="adm-owner">só admin/owner</span>
          </h2>
          <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            Administração do bot: usuários, canais, avisos e sistema.
          </p>
          {stale && (
            <p className="adm-stale" role="status" style={{ marginTop: 6 }}>
              <TriangleAlert size={14} aria-hidden /> Não consegui atualizar agora — mostrando
              os últimos dados.
            </p>
          )}
        </div>
        {sections.map((item) => (
          <button
            key={item.id}
            type="button"
            className="adm-menu-item"
            onClick={() => go(item.id)}
            aria-label={item.title}
          >
            <span className="adm-menu-icon" aria-hidden>
              {item.icon}
            </span>
            <span className="adm-menu-main">
              <span className="adm-menu-title">{item.title}</span>
              <span className="adm-menu-desc">{item.desc}</span>
            </span>
            {item.count && (
              <span className={`adm-count${item.alert ? " adm-count-alert" : ""}`}>{item.count}</span>
            )}
            <span className="adm-chev" aria-hidden>
              <ChevronRight size={20} />
            </span>
          </button>
        ))}
      </section>
    );
  }

  return (
    <>
      {body}
      {selectedUser && (
        <AdminUserSheet
          user={selectedUser}
          channels={channels.filter((c) => c.ownerId === selectedUser.id)}
          isOwner={isOwner}
          isSelf={selfId === selectedUser.id}
          onClose={() => setSelectedUserId(null)}
          onPatch={patchUser}
          onOpenChannel={(channelId) => {
            setSelectedUserId(null);
            onOpenChannel(channelId);
          }}
          onSupport={(user, text) => {
            setSelectedUserId(null);
            setBroadcastPreset({
              audience: "single",
              targetId: user.id,
              targetLabel: `Mensagem de suporte para ${userName(user)}`,
              message: text,
            });
            setSection("broadcast");
            window.history.pushState(null, "", "/admin/dash?tab=notice");
          }}
        />
      )}
    </>
  );
}

function roleBadge(user: User, selfId: number | null, isOwner: boolean) {
  if (user.is_blacklisted) return <AdmBadge kind="err">Bloqueado</AdmBadge>;
  if (isOwner && selfId === user.id) return <AdmBadge kind="info">Owner</AdmBadge>;
  if (user.is_admin) return <AdmBadge kind="info">Admin</AdmBadge>;
  if ((user.channels?.length ?? 0) === 0) return <AdmBadge kind="warn">Sem canal</AdmBadge>;
  return null;
}

function AdminOverviewSection({
  users,
  channels,
  deadTotal,
  stale,
  selfId,
  isOwner,
  go,
  onUser,
}: {
  users: User[];
  channels: Channel[];
  deadTotal: number | null;
  stale: boolean;
  selfId: number | null;
  isOwner: boolean;
  go: (section: AdminSection | null, filter?: UsersFilter) => void;
  onUser: (userId: number) => void;
}) {
  const admins = users.filter((u) => u.is_admin);
  const withCh = users.filter((u) => (u.channels?.length ?? 0) > 0);
  const waiting = users.filter((u) => (u.channels?.length ?? 0) === 0 && !u.is_blacklisted);
  const blocked = users.filter((u) => u.is_blacklisted);
  const fresh = users.filter(isNewUser);
  const activation = users.length ? Math.round((withCh.length / users.length) * 100) : 0;
  const metrics = [
    { icon: <Users size={19} />, value: users.length, label: "Usuários" },
    { icon: <Tv size={19} />, value: channels.length, label: "Canais" },
    { icon: <Shield size={19} />, value: admins.length, label: "Admins" },
    { icon: <Gauge size={19} />, value: `${activation}%`, label: "Ativação" },
  ];
  const health = [
    { label: "Com canal conectado", value: withCh.length, total: users.length },
    { label: "Aguardando ativação", value: waiting.length, total: users.length },
    { label: "Novos nos últimos 7 dias", value: fresh.length, total: users.length },
  ];
  const queue = [...blocked, ...admins.filter((u) => !u.is_blacklisted), ...waiting.filter((u) => !u.is_admin)]
    .filter((u, i, all) => all.indexOf(u) === i)
    .slice(0, 3);

  return (
    <section aria-label="Visão geral" className="adm-sec">
      <AdminHead title="Visão geral" sub="Como o bot está agora." onBack={() => go(null)} />
      {stale && (
        <p className="adm-stale" role="status">
          <TriangleAlert size={14} aria-hidden /> Não consegui atualizar agora — mostrando os
          últimos dados.
        </p>
      )}
      <div className="adm-metrics">
        {metrics.map((metric) => (
          <div key={metric.label} className="adm-metric">
            <span className="adm-metric-icon" aria-hidden>
              {metric.icon}
            </span>
            <p className="adm-metric-value">{metric.value}</p>
            <p className="adm-metric-label">{metric.label}</p>
          </div>
        ))}
      </div>
      <div className="adm-card">
        <p className="adm-label">Saúde da base</p>
        <div className="adm-divide">
          {health.map((item) => (
            <div key={item.label}>
              <div className="adm-row">
                <span className="adm-row-main">
                  <span className="adm-row-title">{item.label}</span>
                </span>
                <span className="adm-count">
                  {item.value} de {item.total}
                </span>
              </div>
              <div className="adm-bar" aria-hidden>
                <div
                  className="adm-bar-fill"
                  style={{ width: `${item.total ? Math.round((item.value / item.total) * 100) : 0}%` }}
                />
              </div>
            </div>
          ))}
        </div>
      </div>
      <div className="adm-stack">
        {deadTotal !== null && deadTotal > 0 && (
          <button type="button" className="adm-alert adm-alert-err" onClick={() => go("monitoramento")}>
            <Wrench size={21} />
            <span className="adm-alert-main">
              <span className="adm-alert-title">
                {deadTotal} {deadTotal === 1 ? "dead-letter na fila" : "dead-letters nas filas"}
              </span>
              <span className="adm-alert-sub">
                Envios que falharam e saíram da fila. Toque para ver no Monitoramento.
              </span>
            </span>
            <ChevronRight size={20} />
          </button>
        )}
        {blocked.length > 0 && (
          <button type="button" className="adm-alert adm-alert-err" onClick={() => go("usuarios", "bloqueados")}>
            <Ban size={21} />
            <span className="adm-alert-main">
              <span className="adm-alert-title">
                {blocked.length} {blocked.length === 1 ? "usuário bloqueado" : "usuários bloqueados"}
              </span>
              <span className="adm-alert-sub">Na blacklist do bot. Toque para revisar.</span>
            </span>
            <ChevronRight size={20} />
          </button>
        )}
        {waiting.length > 0 && (
          <button type="button" className="adm-alert adm-alert-warn" onClick={() => go("usuarios", "sem")}>
            <TriangleAlert size={21} />
            <span className="adm-alert-main">
              <span className="adm-alert-title">
                {waiting.length} {waiting.length === 1 ? "usuário aguardando ativação" : "usuários aguardando ativação"}
              </span>
              <span className="adm-alert-sub">Cadastrados, mas ainda sem canal conectado.</span>
            </span>
            <ChevronRight size={20} />
          </button>
        )}
        {fresh.length > 0 && (
          <button type="button" className="adm-alert adm-alert-info" onClick={() => go("usuarios", "novos")}>
            <UserPlus size={21} />
            <span className="adm-alert-main">
              <span className="adm-alert-title">
                {fresh.length} {fresh.length === 1 ? "novo cadastro" : "novos cadastros"} nos últimos 7 dias
              </span>
              <span className="adm-alert-sub">Toque para ver quem chegou.</span>
            </span>
            <ChevronRight size={20} />
          </button>
        )}
      </div>
      <div className="adm-card">
        <p className="adm-label">Fila de revisão</p>
        <div className="adm-divide">
          {queue.map((user) => (
            <button
              key={user.id}
              type="button"
              className="adm-row"
              onClick={() => onUser(user.id)}
              aria-label={`Abrir ${userName(user)}`}
            >
              <AdmAvatar name={userName(user)} photoUrl={user.photo_url} size={44} />
              <span className="adm-row-main">
                <span className="adm-row-title">{userName(user)}</span>
                <span className="adm-row-sub">
                  {user.username ? `@${user.username.replace(/^@/, "")} · ` : ""}
                  {user.channels?.length ?? 0} {(user.channels?.length ?? 0) === 1 ? "canal" : "canais"}
                </span>
              </span>
              {roleBadge(user, selfId, isOwner)}
              <span className="adm-chev" aria-hidden>
                <ChevronRight size={20} />
              </span>
            </button>
          ))}
        </div>
      </div>
      <button type="button" className="adm-btn" onClick={() => go("broadcast")}>
        <Megaphone size={18} /> Novo broadcast
      </button>
    </section>
  );
}

const USER_CHIPS: { id: UsersFilter; label: string }[] = [
  { id: "todos", label: "Todos" },
  { id: "com", label: "Com canais" },
  { id: "sem", label: "Sem canais" },
  { id: "admins", label: "Admins" },
  { id: "bloqueados", label: "Bloqueados" },
  { id: "novos", label: "Novos (7 dias)" },
];

function AdminUsersSection({
  users,
  selfId,
  isOwner,
  filter,
  onFilter,
  onUser,
  onBack,
}: {
  users: User[];
  selfId: number | null;
  isOwner: boolean;
  filter: UsersFilter;
  onFilter: (filter: UsersFilter) => void;
  onUser: (userId: number) => void;
  onBack: () => void;
}) {
  const [query, setQuery] = useState("");
  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return users.filter((user) => {
      const channelsCount = user.channels?.length ?? 0;
      if (filter === "com" && channelsCount === 0) return false;
      if (filter === "sem" && channelsCount > 0) return false;
      if (filter === "admins" && !user.is_admin) return false;
      if (filter === "bloqueados" && !user.is_blacklisted) return false;
      if (filter === "novos" && !isNewUser(user)) return false;
      if (!q) return true;
      return (
        userName(user).toLowerCase().includes(q) ||
        (user.username || "").toLowerCase().includes(q.replace(/^@/, "")) ||
        String(user.id).includes(q)
      );
    });
  }, [users, filter, query]);

  return (
    <section aria-label="Usuários" className="adm-sec">
      <AdminHead title="Usuários" sub="Toque num usuário para ver canais e ações." onBack={onBack} />
      <SearchChips
        query={query}
        onQuery={setQuery}
        placeholder="Buscar por nome, @username ou ID"
        searchLabel="Buscar usuários"
        chips={USER_CHIPS}
        chip={filter}
        onChip={onFilter}
        chipsLabel="Filtrar usuários"
      />
      <p className="adm-hint" style={{ marginTop: 0 }}>
        {visible.length} {visible.length === 1 ? "usuário" : "usuários"}
      </p>
      {visible.length === 0 ? (
        <AdmEmpty title="Nenhum usuário aqui" text="Nenhum usuário bate com a busca e o filtro atuais." />
      ) : (
        <div className="adm-card">
          <div className="adm-divide">
            {visible.map((user) => (
              <button
                key={user.id}
                type="button"
                className="adm-row"
                onClick={() => onUser(user.id)}
                aria-label={`Abrir ${userName(user)}`}
              >
                <AdmAvatar name={userName(user)} photoUrl={user.photo_url} size={44} />
                <span className="adm-row-main">
                  <span className="adm-row-title">{userName(user)}</span>
                  <span className="adm-row-sub">
                    {user.username ? `@${user.username.replace(/^@/, "")} · ` : ""}
                    {user.channels?.length ?? 0} {(user.channels?.length ?? 0) === 1 ? "canal" : "canais"} · desde{" "}
                    {formatDate(user.created_at)}
                  </span>
                </span>
                {roleBadge(user, selfId, isOwner)}
                <span className="adm-chev" aria-hidden>
                  <ChevronRight size={20} />
                </span>
              </button>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}

type ChannelsFilter = "todos" | "dono" | "sem-dono" | "dados" | "recentes";
const CHANNEL_CHIPS: { id: ChannelsFilter; label: string }[] = [
  { id: "todos", label: "Todos" },
  { id: "dono", label: "Com proprietário" },
  { id: "sem-dono", label: "Sem proprietário" },
  { id: "dados", label: "Com dados" },
  { id: "recentes", label: "Recentes" },
];

function AdminChannelsSection({
  channels,
  users,
  initialChannelId,
  onBack,
  onOpenChannel,
}: {
  channels: Channel[];
  users: User[];
  initialChannelId: number | null;
  onBack: () => void;
  onOpenChannel: (channelId: number) => void;
}) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ChannelsFilter>("todos");
  const [expandedId, setExpandedId] = useState<number | null>(initialChannelId);
  const ownerOf = (channel: Channel) => users.find((u) => u.id === channel.ownerId);
  const hasData = (channel: Channel) =>
    Boolean(channel.defaultCaption?.caption) || (channel.buttons?.length ?? 0) > 0;

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    const list = channels.filter((channel) => {
      if (filter === "dono" && !channel.ownerId) return false;
      if (filter === "sem-dono" && channel.ownerId) return false;
      if (filter === "dados" && !hasData(channel)) return false;
      if (!q) return true;
      const owner = ownerOf(channel);
      return (
        (channel.title || "").toLowerCase().includes(q) ||
        channelUsernameOf(channel).toLowerCase().includes(q) ||
        (owner ? userName(owner).toLowerCase().includes(q) : false) ||
        String(channel.id).includes(q)
      );
    });
    if (filter === "recentes") {
      return [...list].sort(
        (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
      );
    }
    return list;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channels, users, filter, query]);

  return (
    <section aria-label="Canais" className="adm-sec">
      <AdminHead title="Canais" sub="Toque num canal para ver os detalhes." onBack={onBack} />
      <SearchChips
        query={query}
        onQuery={setQuery}
        placeholder="Buscar por título, @username, dono ou ID"
        searchLabel="Buscar canais"
        chips={CHANNEL_CHIPS}
        chip={filter}
        onChip={setFilter}
        chipsLabel="Filtrar canais"
      />
      <p className="adm-hint" style={{ marginTop: 0 }}>
        {visible.length} {visible.length === 1 ? "canal" : "canais"}
      </p>
      {visible.length === 0 ? (
        <AdmEmpty title="Nenhum canal aqui" text="Nenhum canal bate com a busca e o filtro atuais." />
      ) : (
        <div className="adm-card">
          <div className="adm-divide">
            {visible.map((channel) => {
              const owner = ownerOf(channel);
              const expanded = expandedId === channel.id;
              const recent = Date.now() - new Date(channel.created_at).getTime() < 7 * 24 * 60 * 60 * 1000;
              return (
                <div key={channel.id}>
                  <button
                    type="button"
                    className="adm-row"
                    aria-expanded={expanded}
                    aria-label={channel.title || "Canal sem nome"}
                    onClick={() => setExpandedId(expanded ? null : channel.id)}
                  >
                    <AdmAvatar name={channel.title || "?"} size={44} />
                    <span className="adm-row-main">
                      <span className="adm-row-title">{channel.title || "Canal sem nome"}</span>
                      <span className="adm-row-sub">
                        {channelUsernameOf(channel) || "Sem @username"}
                        {owner ? ` · ${userName(owner)}` : " · Sem proprietário"}
                      </span>
                      <span className="adm-badges">
                        {hasData(channel) ? (
                          <AdmBadge kind="ok">Com legenda/botões</AdmBadge>
                        ) : (
                          <AdmBadge kind="warn">Sem dados</AdmBadge>
                        )}
                        {recent && <AdmBadge kind="info">Recente</AdmBadge>}
                      </span>
                    </span>
                    <span className="adm-chev" aria-hidden>
                      <ChevronDown size={20} style={{ transform: expanded ? "rotate(180deg)" : undefined }} />
                    </span>
                  </button>
                  {expanded && (
                    <div style={{ marginTop: 12 }}>
                      <div className="adm-kv-box">
                        <div className="adm-kv">
                          <span className="adm-kv-k">ID do canal</span>
                          <span className="adm-kv-v">
                            <CopyId id={channel.id} label={channel.title || "canal"} />
                          </span>
                        </div>
                        <div className="adm-kv">
                          <span className="adm-kv-k">Proprietário</span>
                          <span className="adm-kv-v">
                            {owner ? `${userName(owner)} (${owner.id})` : "Sem proprietário"}
                          </span>
                        </div>
                        <div className="adm-kv">
                          <span className="adm-kv-k">Adicionado em</span>
                          <span className="adm-kv-v">{formatDate(channel.created_at)}</span>
                        </div>
                      </div>
                      <button
                        type="button"
                        className="adm-btn"
                        style={{ marginTop: 12 }}
                        onClick={() => onOpenChannel(channel.id)}
                      >
                        Ir para Dashboard do Canal
                      </button>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </section>
  );
}

function AdminUserSheet({
  user,
  channels,
  isOwner,
  isSelf,
  onClose,
  onPatch,
  onOpenChannel,
  onSupport,
}: {
  user: User;
  channels: Channel[];
  isOwner: boolean;
  isSelf: boolean;
  onClose: () => void;
  onPatch: (userId: number, patch: Partial<User>) => void;
  onOpenChannel: (channelId: number) => void;
  onSupport: (user: User, text: string) => void;
}) {
  const [supportText, setSupportText] = useState("");
  const [confirm, setConfirm] = useState<ConfirmState | null>(null);
  const name = userName(user);
  const isOwnerAccount = isOwner && isSelf;

  const toggleAdmin = () => {
    setConfirm({
      title: user.is_admin ? `Remover admin de ${name}?` : `Tornar ${name} admin?`,
      text: user.is_admin
        ? "Ele perde o acesso ao painel admin na hora."
        : "Ele passa a acessar o painel admin, exceto as ações só do owner.",
      confirmLabel: user.is_admin ? "Remover admin" : "Tornar admin",
      danger: user.is_admin,
      onConfirm: async () => {
        try {
          const result = await toggleUserAdmin(user.id);
          onPatch(user.id, { is_admin: result.isAdmin });
          toast.success(result.isAdmin ? `${name} agora é admin.` : `Admin removido de ${name}.`);
        } catch (err) {
          toast.error(err instanceof Error ? err.message : "Erro ao alterar o admin");
        }
      },
    });
  };

  const toggleBlacklist = () => {
    setConfirm({
      title: user.is_blacklisted ? `Tirar ${name} da blacklist?` : `Colocar ${name} na blacklist?`,
      text: user.is_blacklisted
        ? "Ele volta a usar o bot e a dashboard normalmente."
        : "Ele perde o acesso ao bot e à dashboard. Os canais dele param de ser editados.",
      confirmLabel: user.is_blacklisted ? "Tirar da blacklist" : "Bloquear",
      danger: !user.is_blacklisted,
      onConfirm: async () => {
        try {
          const result = await toggleUserBlacklist(user.id);
          onPatch(user.id, { is_blacklisted: result.isBlacklisted });
          toast.success(
            result.isBlacklisted ? `${name} entrou na blacklist.` : `${name} saiu da blacklist.`,
          );
        } catch (err) {
          toast.error(err instanceof Error ? err.message : "Erro ao alterar a blacklist");
        }
      },
    });
  };

  return (
    <>
      <BottomSheet
        ariaLabel={`Usuário ${name}`}
        title={name}
        subtitle={`${user.username ? `@${user.username.replace(/^@/, "")} · ` : ""}desde ${formatDate(user.created_at)}`}
        onClose={onClose}
      >
        <div className="adm-stack">
          <div className="flex items-center gap-3">
            <AdmAvatar name={name} photoUrl={user.photo_url} size={52} />
            <span className="min-w-0 flex-1">
              <span className="adm-badges" style={{ marginTop: 0 }}>
                {user.is_blacklisted && <AdmBadge kind="err">Bloqueado</AdmBadge>}
                {isOwnerAccount && <AdmBadge kind="info">Owner</AdmBadge>}
                {user.is_admin && !isOwnerAccount && <AdmBadge kind="info">Admin</AdmBadge>}
                {channels.length === 0 && <AdmBadge kind="warn">Sem canal</AdmBadge>}
              </span>
              <span style={{ display: "block", marginTop: 6 }}>
                <CopyId id={user.id} label={name} />
              </span>
            </span>
          </div>

          <div>
            <p className="adm-label">Canais do usuário</p>
            {channels.length === 0 ? (
              <p className="adm-hint" style={{ marginTop: 0 }}>Nenhum canal conectado ainda.</p>
            ) : (
              <div className="adm-stack">
                {channels.map((channel) => (
                  <button
                    key={channel.id}
                    type="button"
                    className="adm-radio"
                    aria-label={`Abrir dashboard de ${channel.title || "canal"}`}
                    onClick={() => onOpenChannel(channel.id)}
                  >
                    <AdmAvatar name={channel.title || "?"} size={40} />
                    <span className="adm-row-main">
                      <span className="adm-row-title">{channel.title || "Canal sem nome"}</span>
                      <span className="adm-row-sub">
                        {channelUsernameOf(channel) || "Sem @username"} · desde {formatDate(channel.created_at)}
                      </span>
                    </span>
                    <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
                  </button>
                ))}
              </div>
            )}
          </div>

          <div>
            <p className="adm-label">Mensagem de suporte</p>
            <textarea
              className="adm-textarea"
              rows={3}
              value={supportText}
              onChange={(e) => setSupportText(e.target.value)}
              placeholder={`Escreva a mensagem que o bot envia no privado de ${name}`}
              aria-label="Mensagem de suporte"
            />
            <button
              type="button"
              className="adm-btn"
              style={{ marginTop: 10 }}
              onClick={() => onSupport(user, supportText)}
            >
              <Send size={17} /> Enviar
            </button>
            <p className="adm-hint">
              Abre o broadcast já direcionado para {name} (passos de texto, mídia e revisão).
            </p>
          </div>

          {isOwnerAccount ? (
            <p className="adm-hint" style={{ textAlign: "center" }}>
              Conta do owner: admin e blacklist não se aplicam.
            </p>
          ) : (
            <div className="adm-stack">
              <button
                type="button"
                className={`adm-btn-soft${!isOwner ? " adm-disabled" : ""}`}
                disabled={!isOwner}
                onClick={toggleAdmin}
                aria-label={isOwner ? undefined : `${user.is_admin ? "Remover admin" : "Tornar admin"} (só owner)`}
              >
                <Shield size={17} /> {user.is_admin ? "Remover admin" : "Tornar admin"}{" "}
                {!isOwner && <OwnerBadge />}
              </button>
              <button
                type="button"
                className={`adm-btn-danger${!isOwner ? " adm-disabled" : ""}`}
                disabled={!isOwner}
                onClick={toggleBlacklist}
                aria-label={isOwner ? undefined : `${user.is_blacklisted ? "Tirar da blacklist" : "Blacklist"} (só owner)`}
              >
                <Ban size={17} /> {user.is_blacklisted ? "Tirar da blacklist" : "Blacklist"}{" "}
                {!isOwner && <OwnerBadge />}
              </button>
            </div>
          )}
        </div>
      </BottomSheet>
      {confirm && <ConfirmSheet state={confirm} onClose={() => setConfirm(null)} />}
    </>
  );
}

function AdminAuditSection({
  users,
  onBack,
  onCleaned,
}: {
  users: User[];
  onBack: () => void;
  onCleaned: () => void;
}) {
  const [scanning, setScanning] = useState(false);
  const [results, setResults] = useState<AuditResult[] | null>(null);
  const [unknownCount, setUnknownCount] = useState(0);
  const [lastScan, setLastScan] = useState<Date | null>(null);
  const [cleaned, setCleaned] = useState<Set<number>>(new Set());
  const [confirm, setConfirm] = useState<ConfirmState | null>(null);

  const scan = async () => {
    if (scanning) return;
    setScanning(true);
    try {
      const result = await fetchAuditCheckbot();
      setResults(result.results);
      setUnknownCount(result.unknownCount);
      setLastScan(new Date());
      setCleaned(new Set());
      toast.success("Varredura concluída.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro na varredura");
    } finally {
      setScanning(false);
    }
  };

  const totalChannels = (results ?? []).reduce((sum, group) => sum + group.channels.length, 0);
  const ownerName = (group: AuditResult) => {
    const user = users.find((u) => u.id === group.userId);
    return user ? userName(user) : group.firstName || `Usuário ${group.userId}`;
  };

  const cleanGroup = (group: AuditResult) => {
    const name = ownerName(group);
    setConfirm({
      title: `Limpar tudo de ${name}?`,
      text: `O bot legado é removido de ${group.channels.length} ${group.channels.length === 1 ? "canal" : "canais"} deste dono. Isso não pode ser desfeito.`,
      confirmLabel: "Limpar tudo",
      danger: true,
      typeToConfirm: true,
      onConfirm: async () => {
        try {
          const result = await bulkDeleteChannels(
            group.userId,
            group.channels.map((c) => c.id),
          );
          setCleaned((prev) => new Set(prev).add(group.userId));
          toast.success(
            result.failedIds && result.failedIds.length > 0
              ? `Limpeza parcial: ${result.deletedCount} removidos, ${result.failedIds.length} falharam.`
              : `Bot legado removido dos canais de ${name}.`,
          );
          onCleaned();
        } catch (err) {
          toast.error(err instanceof Error ? err.message : "Erro ao limpar os canais");
        }
      },
    });
  };

  return (
    <section aria-label="Auditoria" className="adm-sec">
      <AdminHead
        title="Auditoria"
        sub="Checkbot: encontra canais onde o bot legado ainda é admin."
        onBack={onBack}
      />
      <div className="adm-card">
        <p className="text-sm font-semibold leading-relaxed text-[var(--dim)]">
          A varredura confere os admins de todos os canais conectados e agrupa por dono os que ainda têm o
          bot antigo como administrador.
        </p>
        <button type="button" className="adm-btn" style={{ marginTop: 14 }} disabled={scanning} onClick={() => void scan()}>
          {scanning ? <Loader2 size={18} className="adm-spin" /> : <ScanSearch size={18} />}
          {scanning ? "Varrendo canais…" : "Varrer canais"}
        </button>
        {lastScan && (
          <p className="adm-hint" style={{ textAlign: "center" }}>
            Última varredura: {lastScan.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })}
          </p>
        )}
      </div>

      {scanning && (
        <div className="adm-empty">
          <Loader2 size={26} className="adm-spin" style={{ margin: "0 auto" }} aria-hidden />
          <p className="adm-empty-title">Varrendo canais…</p>
          <p className="adm-empty-text">Conferindo os administradores dos canais conectados.</p>
        </div>
      )}

      {!scanning && results !== null && (
        <>
          <p className="adm-hint" style={{ marginTop: 0 }}>
            {totalChannels} {totalChannels === 1 ? "canal com o bot legado" : "canais com o bot legado"}
            {unknownCount > 0 ? ` · ${unknownCount} inconclusivos` : ""}
          </p>
          {unknownCount > 0 && (
            <div className="adm-alert adm-alert-warn" role="status">
              <TriangleAlert size={21} />
              <span className="adm-alert-main">
                <span className="adm-alert-title">
                  {unknownCount} {unknownCount === 1 ? "canal inconclusivo" : "canais inconclusivos"}
                </span>
                <span className="adm-alert-sub">
                  Sem permissão para listar os admins ou canal privado sem username; verificação incompleta.
                </span>
              </span>
            </div>
          )}
          {results.length === 0 ? (
            <AdmEmpty title="Tudo limpo" text="Nenhum canal com o bot legado como administrador." />
          ) : (
            results.map((group) => {
              const isCleaned = cleaned.has(group.userId);
              return (
                <div key={group.userId} className="adm-card">
                  <div className="adm-row">
                    <AdmAvatar name={ownerName(group)} size={44} />
                    <span className="adm-row-main">
                      <span className="adm-row-title">{ownerName(group)}</span>
                      <span className="adm-row-sub">
                        {group.channels.length} {group.channels.length === 1 ? "canal" : "canais"} com o bot legado
                      </span>
                    </span>
                    {isCleaned ? (
                      <AdmBadge kind="ok">Limpo</AdmBadge>
                    ) : (
                      <AdmBadge kind="warn">Pendente</AdmBadge>
                    )}
                  </div>
                  <div className="adm-divide" style={{ marginTop: 12 }}>
                    {group.channels.map((channel) => (
                      <div key={channel.id} className="adm-row">
                        <AdmAvatar name={channel.title || "?"} size={38} />
                        <span className="adm-row-main">
                          <span className="adm-row-title">{channel.title || "Canal sem nome"}</span>
                          <span className="adm-row-sub">{channelUsernameOf(channel) || "Sem @username"}</span>
                        </span>
                        <CopyId id={channel.id} label={channel.title || "canal"} />
                      </div>
                    ))}
                  </div>
                  {!isCleaned && (
                    <button
                      type="button"
                      className="adm-btn-danger"
                      style={{ marginTop: 14 }}
                      onClick={() => cleanGroup(group)}
                    >
                      Limpar tudo
                    </button>
                  )}
                </div>
              );
            })
          )}
        </>
      )}
      {confirm && <ConfirmSheet state={confirm} onClose={() => setConfirm(null)} />}
    </section>
  );
}
