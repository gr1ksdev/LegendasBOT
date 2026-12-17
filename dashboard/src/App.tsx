import { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import { Captions, Home, LayoutGrid, Moon, Plus, Settings, Sun } from "lucide-react";
import { login } from "./api/auth";
import { UNAUTHORIZED_EVENT, isAbortError } from "./api/client";
import { disconnectChannel, fetchChannel, fetchMyChannels } from "./api/channels";
import { fetchSchedules, type ScheduleDTO } from "./api/schedules";
import { Agendamentos } from "./components/Agendamentos";
import { ChannelOverview, ChannelsList } from "./components/Channels";
import { LegendasTab } from "./components/LegendasTab";
import { BotoesTab } from "./components/BotoesTab";
import { ChannelConfig } from "./components/ChannelConfig";
import type { ChannelDTO } from "./types.generated";
import { UserAvatar, fullName } from "./components/UserAvatar";
import { PostComposerSheet } from "./components/PostComposerSheet";
import { TemplatesEntryCard, TemplatesPage } from "./components/Templates";
import { AdminEntryCard, sectionFromTab, type AdminSection } from "./components/AdminEntry";

// Painel Admin fora do bundle principal: usuário comum nunca baixa
// broadcast/monitoramento/config; admin baixa ao abrir o painel.
const AdminPage = lazy(() =>
  import("./components/Admin").then((m) => ({ default: m.AdminPage })),
);
import { Toaster, toast } from "./components/Toast";
import { useTheme } from "./useTheme";
import "./types";

/* Nova dashboard do LegendasBOT — casca visual do app de nutrição
 * aprovado (design system, proporções, temas e footer de abas).
 * Passo atual: lista de canais, overview, aba Legendas (legenda
 * padrão + New Pack), aba Botões, aba Config do canal e Meus
 * Templates (/templates) ligados na API.
 * Admin entra nos próximos passos;
 * a dashboard anterior está em dashboard-legacy/. */

type Tab = "inicio" | "legendas" | "botoes" | "config";

const TABS: { id: Tab; label: string; icon: typeof Home }[] = [
  { id: "inicio", label: "Início", icon: Home },
  { id: "legendas", label: "Legendas", icon: Captions },
  { id: "botoes", label: "Botões", icon: LayoutGrid },
  { id: "config", label: "Configurações", icon: Settings },
];

interface Profile {
  id: number | null;
  name: string;
  username: string;
  photoUrl?: string;
  role?: string;
}

type AuthState = "loading" | "authenticated" | "guest" | "error" | "blacklisted";

function greeting(): string {
  const hour = new Date().getHours();
  if (hour < 12) return "Bom dia";
  if (hour < 18) return "Boa tarde";
  return "Boa noite";
}

export default function App() {
  const [tab, setTab] = useState<Tab>("inicio");
  const [composerOpen, setComposerOpen] = useState(false);
  const [auth, setAuth] = useState<AuthState>("loading");
  const [profile, setProfile] = useState<Profile | null>(null);
  const [authError, setAuthError] = useState("");
  const [channels, setChannels] = useState<ChannelDTO[]>([]);
  const [channelsLoading, setChannelsLoading] = useState(false);
  const [channelsError, setChannelsError] = useState("");
  const [selected, setSelected] = useState<ChannelDTO | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [schedules, setSchedules] = useState<ScheduleDTO[]>([]);
  // Tela Agendamentos do canal (sem aba: footer fica em Início).
  const [showSchedules, setShowSchedules] = useState(false);
  // Página Meus Templates (/templates, sem aba: footer em Início).
  const [showTemplates, setShowTemplates] = useState(() => parseRoute().templates);
  // Painel Admin (/admin/dash): só admin/owner; usuário comum que
  // cair na rota volta pra home (efeito pós-login abaixo).
  const [showAdmin, setShowAdmin] = useState(false);
  const [adminSection, setAdminSection] = useState<AdminSection | null>(null);
  const [adminChannelId, setAdminChannelId] = useState<number | null>(null);
  const [disconnecting, setDisconnecting] = useState(false);
  // Edição de legenda não salva: a aba fica montada (escondida) ao
  // trocar de aba, então nada se perde; sair do canal pede confirmação.
  const [captionsDirty, setCaptionsDirty] = useState(false);
  const [buttonsDirty, setButtonsDirty] = useState(false);
  const unsavedDirty = captionsDirty || buttonsDirty;
  const [pendingDiscard, setPendingDiscard] = useState<(() => void) | null>(null);
  const initialRoute = useRef(parseRoute());
  const selectedRef = useRef<ChannelDTO | null>(null);
  const channelsRef = useRef<ChannelDTO[]>([]);
  const profileRef = useRef<Profile | null>(null);
  const authRef = useRef<AuthState>("loading");
  // Race de troca de canal: cada abertura aborta a anterior e só a
  // mais recente escreve estado (resposta velha não sobrescreve).
  const channelAbortRef = useRef<AbortController | null>(null);
  const schedulesAbortRef = useRef<AbortController | null>(null);
  profileRef.current = profile;
  authRef.current = auth;
  const { setPref: setThemePref, isDark } = useTheme();

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const tg = window.Telegram?.WebApp;
      tg?.ready();
      tg?.expand();
      const initData = tg?.initData || "";
      const tgUser = tg?.initDataUnsafe?.user;

      // Fora do Telegram: mesma postura de antes na raiz — casca em
      // modo convidado, sem sessão (login exige InitData válido).
      if (!initData || !tgUser) {
        if (!cancelled) setAuth("guest");
        return;
      }

      try {
        const res = await login(initData, tgUser.id);
        if (!res.success) throw new Error(res.message || "Falha no login");
        if (cancelled) return;
        if (res.data?.isBlacklisted) {
          setAuth("blacklisted");
          return;
        }
        // Nome/foto: preferir o que o backend validou e sincronizou
        // neste login; InitData ao vivo como reserva.
        setProfile({
          id: tgUser.id,
          name:
            fullName(res.data?.first_name, res.data?.last_name) ||
            fullName(tgUser.first_name, tgUser.last_name) ||
            "Usuário",
          username: res.data?.username || (tgUser.username ? `@${tgUser.username}` : ""),
          photoUrl: res.data?.photo_url || tgUser.photo_url,
          role: res.data?.role,
        });
        setAuth("authenticated");
        // initData nunca persiste: é credencial assinada reutilizável.
        // Apaga o que versões antigas gravaram no CloudStorage.
        const cloud = (tg as { CloudStorage?: { removeItem?: (k: string) => void } } | undefined)
          ?.CloudStorage;
        try {
          cloud?.removeItem?.("initData");
        } catch {
          /* CloudStorage indisponível em clientes antigos */
        }
      } catch (err) {
        if (cancelled) return;
        setAuthError(err instanceof Error ? err.message : "Erro na autenticação");
        setAuth("error");
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // 401 em qualquer chamada: sessão caiu (expirou/revogada). Volta
  // pra tela de autenticação em vez de erros soltos por tela.
  useEffect(() => {
    const onUnauthorized = () => {
      if (authRef.current !== "authenticated") return;
      channelAbortRef.current?.abort();
      schedulesAbortRef.current?.abort();
      setSelected(null);
      selectedRef.current = null;
      setChannels([]);
      channelsRef.current = [];
      setSchedules([]);
      setShowAdmin(false);
      setShowTemplates(false);
      setShowSchedules(false);
      setComposerOpen(false);
      setAuthError("Sua sessão expirou.");
      setAuth("error");
    };
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);

  const loadChannels = useCallback(async (signal?: AbortSignal) => {
    setChannelsLoading(true);
    setChannelsError("");
    try {
      const list = await fetchMyChannels(signal);
      if (signal?.aborted) return list;
      setChannels(list);
      channelsRef.current = list;
      return list;
    } catch (err) {
      if (isAbortError(err)) return [];
      setChannelsError(err instanceof Error ? err.message : "Erro ao carregar canais");
      return [];
    } finally {
      if (!signal?.aborted) setChannelsLoading(false);
    }
  }, []);

  const refreshSchedules = useCallback(async () => {
    schedulesAbortRef.current?.abort();
    const controller = new AbortController();
    schedulesAbortRef.current = controller;
    try {
      setSchedules(await fetchSchedules(controller.signal));
    } catch {
      // Lista de agendamentos é complementar: mantém a atual.
    }
  }, []);

  const openChannel = useCallback(
    async (channel: ChannelDTO, push = true, schedulesView = false, prefetched?: ChannelDTO) => {
    setSelected(channel);
    selectedRef.current = channel;
    setTab("inicio");
    setShowTemplates(false);
    setShowAdmin(false);
    setShowSchedules(schedulesView);
    if (push) {
      window.history.pushState(
        null,
        "",
        schedulesView ? `/dashboard/${channel.id}/agendamentos` : `/dashboard/${channel.id}`,
      );
    }
    channelAbortRef.current?.abort();
    const controller = new AbortController();
    channelAbortRef.current = controller;
    if (prefetched) {
      setSelected(prefetched);
      selectedRef.current = prefetched;
    }
    setDetailLoading(true);
    try {
      const [detail, mySchedules] = await Promise.all([
        prefetched
          ? Promise.resolve({ channel: prefetched })
          : fetchChannel(channel.id, controller.signal),
        fetchSchedules(controller.signal).catch((err) => {
          if (isAbortError(err)) throw err;
          return [] as ScheduleDTO[];
        }),
      ]);
      if (controller.signal.aborted) return;
      setSelected(detail.channel);
      selectedRef.current = detail.channel;
      setChannels((prev) => {
        const next = prev.map((c) => (c.id === detail.channel.id ? detail.channel : c));
        channelsRef.current = next;
        return next;
      });
      setSchedules(mySchedules);
    } catch (err) {
      if (!isAbortError(err)) {
        toast.error(err instanceof Error ? err.message : "Erro ao carregar o canal");
      }
    } finally {
      if (!controller.signal.aborted) setDetailLoading(false);
    }
    },
    [],
  );

  const backToChannels = useCallback((push = true) => {
    channelAbortRef.current?.abort();
    setDetailLoading(false);
    setSelected(null);
    selectedRef.current = null;
    setTab("inicio");
    setShowTemplates(false);
    setShowAdmin(false);
    setShowSchedules(false);
    if (push) window.history.pushState(null, "", "/me/channels");
  }, []);

  const openSchedules = useCallback(() => {
    if (!selectedRef.current) return;
    setShowSchedules(true);
    window.history.pushState(null, "", `/dashboard/${selectedRef.current.id}/agendamentos`);
    void refreshSchedules();
  }, [refreshSchedules]);

  const openTemplates = useCallback(() => {
    setTab("inicio");
    setShowAdmin(false);
    setShowTemplates(true);
    window.history.pushState(null, "", "/templates");
  }, []);

  const closeTemplates = useCallback(() => {
    setShowTemplates(false);
    setTab("inicio");
    window.history.pushState(
      null,
      "",
      selectedRef.current ? `/dashboard/${selectedRef.current.id}` : "/me/channels",
    );
  }, []);

  const openAdmin = useCallback((section: AdminSection | null = null, channelId: number | null = null) => {
    setTab("inicio");
    setShowTemplates(false);
    setShowSchedules(false);
    setAdminSection(section);
    setAdminChannelId(channelId);
    setShowAdmin(true);
    window.history.pushState(null, "", "/admin/dash");
  }, []);

  const closeAdmin = useCallback(() => {
    setShowAdmin(false);
    setTab("inicio");
    window.history.pushState(null, "", "/me/channels");
  }, []);

  // Canal de outro dono vindo do admin: busca o detalhe (admin tem
  // acesso) e entra no overview dele como canal selecionado.
  const openChannelFromAdmin = useCallback(
    async (channelId: number) => {
      channelAbortRef.current?.abort();
      const controller = new AbortController();
      channelAbortRef.current = controller;
      try {
        const detail = await fetchChannel(channelId, controller.signal);
        if (controller.signal.aborted) return;
        setShowAdmin(false);
        void openChannel(detail.channel, true, false, detail.channel);
      } catch (err) {
        if (!isAbortError(err)) {
          toast.error(err instanceof Error ? err.message : "Erro ao abrir o canal");
        }
      }
    },
    [openChannel],
  );

  const closeSchedules = useCallback((push = true) => {
    setShowSchedules(false);
    if (push && selectedRef.current) {
      window.history.pushState(null, "", `/dashboard/${selectedRef.current.id}`);
    }
  }, []);

  // Sair do canal com legenda editada e não salva pede confirmação
  // antes de descartar. Trocar de aba não descarta: a aba Legendas
  // continua montada, só escondida.
  const guardDiscard = useCallback(
    (action: () => void) => {
      if (unsavedDirty) setPendingDiscard(() => action);
      else action();
    },
    [unsavedDirty],
  );

  useEffect(() => {
    if (!unsavedDirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [unsavedDirty]);

  const handleChannelUpdated = useCallback((updated: ChannelDTO) => {
    setSelected(updated);
    selectedRef.current = updated;
    setChannels((prev) => {
      const next = prev.map((c) => (c.id === updated.id ? updated : c));
      channelsRef.current = next;
      return next;
    });
  }, []);

  // Logado: carrega a lista; se a URL já traz um canal
  // (/dashboard/:channelId), entra direto no overview dele.
  useEffect(() => {
    if (auth !== "authenticated") return;
    const controller = new AbortController();
    (async () => {
      const list = await loadChannels(controller.signal);
      if (controller.signal.aborted) return;
      const wanted = initialRoute.current;
      if (wanted.admin) {
        if (profile?.role === "admin" || profile?.role === "owner") {
          setAdminSection(sectionFromTab(wanted.tab));
          setAdminChannelId(wanted.adminChannelId);
          setShowAdmin(true);
        } else {
          // Usuário comum na rota do admin: volta pra home.
          window.history.replaceState(null, "", "/me/channels");
        }
        return;
      }
      if (wanted.channelId) {
        const found = list.find((c) => c.id === wanted.channelId);
        if (found) void openChannel(found, false, wanted.schedules);
        else window.history.replaceState(null, "", "/me/channels");
      }
    })();
    return () => controller.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [auth, loadChannels, openChannel, profile?.role]);

  // Botão voltar do celular/navegador sincroniza lista <-> canal.
  // Rota do admin pra usuário comum e canal fora da lista voltam
  // pra home (antes prendia numa tela vazia: showAdmin ligado sem
  // renderizar o painel, ou canal inexistente sem sair do lugar).
  useEffect(() => {
    const onPop = () => {
      const route = parseRoute();
      const role = profileRef.current?.role;
      if (route.admin) {
        if (role !== "admin" && role !== "owner") {
          window.history.replaceState(null, "", "/me/channels");
          backToChannels(false);
          return;
        }
        setTab("inicio");
        setShowTemplates(false);
        setAdminSection(sectionFromTab(route.tab));
        setAdminChannelId(route.adminChannelId);
        setShowAdmin(true);
        return;
      }
      setShowAdmin(false);
      if (route.templates) {
        setTab("inicio");
        setShowTemplates(true);
        return;
      }
      setShowTemplates(false);
      if (!route.channelId) {
        backToChannels(false);
        return;
      }
      // Mesmo canal: só alterna overview <-> agendamentos.
      if (selectedRef.current?.id === route.channelId) {
        setTab("inicio");
        setShowSchedules(route.schedules);
        return;
      }
      const found = channelsRef.current.find((c) => c.id === route.channelId);
      if (found) {
        void openChannel(found, false, route.schedules);
      } else {
        window.history.replaceState(null, "", "/me/channels");
        backToChannels(false);
      }
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, [backToChannels, openChannel]);

  const handleDisconnect = async () => {
    if (!selected) return;
    setDisconnecting(true);
    try {
      await disconnectChannel(selected.id);
      setChannels((prev) => {
        const next = prev.filter((c) => c.id !== selected.id);
        channelsRef.current = next;
        return next;
      });
      backToChannels();
      toast.success("Canal desconectado.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao desconectar o canal");
    } finally {
      setDisconnecting(false);
    }
  };

  const displayName = profile?.name ?? "Convidado";
  // Canal de outro dono (admin abrindo pelo painel): backend
  // autoriza admin, mas ações destrutivas de posse (desconectar,
  // transferir) não aparecem pra quem não é o dono.
  const isChannelOwner = Boolean(
    selected && profile?.id != null && selected.ownerId === profile.id,
  );

  return (
    <div className="bg-[var(--backdrop)] sm:flex sm:min-h-dvh sm:items-center sm:justify-center sm:py-6">
      <div className="relative mx-auto flex h-dvh w-full max-w-[430px] flex-col overflow-hidden bg-[var(--bg)] sm:h-[min(900px,calc(100dvh-3rem))] sm:rounded-[2.6rem] sm:shadow-2xl sm:ring-1 sm:ring-black/15">
        <main className="flex-1 overflow-y-auto pb-32 pt-safe">
          <div className="flex flex-col gap-3.5 px-3.5 pt-3">
            <header className="flex items-center gap-3">
              <div
                aria-label="Sua foto de perfil"
                className="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-full bg-[var(--surface)] text-base font-black text-[var(--text)] shadow-sm"
              >
                <UserAvatar photoUrl={profile?.photoUrl} name={displayName} />
              </div>
              <div className="min-w-0 flex-1">
                <p className="text-sm font-semibold text-[var(--dim)]">{greeting()} 👋</p>
                <h1 className="truncate text-xl font-black text-[var(--text)]">
                  {auth === "loading" ? "Carregando…" : displayName}
                </h1>
              </div>
              <button
                type="button"
                onClick={() => setThemePref(isDark ? "light" : "dark")}
                aria-label={isDark ? "Ativar modo claro" : "Ativar modo escuro"}
                className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface)] text-[var(--text)] shadow-sm"
              >
                {isDark ? <Sun size={21} /> : <Moon size={21} />}
              </button>
              <button
                type="button"
                onClick={() => {
                  setShowTemplates(false);
                  setShowAdmin(false);
                  setTab("config");
                }}
                aria-label="Configurações"
                className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface)] text-[var(--text)] shadow-sm"
              >
                <Settings size={21} />
              </button>
            </header>

            {auth === "error" && (
              <p role="alert" className="rounded-2xl bg-[var(--error-bg)] px-4 py-3 text-sm font-bold text-[var(--error-text)]">
                Não foi possível autenticar pelo Telegram. {authError} Feche e abra a dashboard de novo pelo bot.
              </p>
            )}
            {auth === "blacklisted" && (
              <p role="alert" className="rounded-2xl bg-[var(--error-bg)] px-4 py-3 text-sm font-bold text-[var(--error-text)]">
                Sua conta está bloqueada no bot. Fale com o suporte para mais informações.
              </p>
            )}
            {auth === "guest" && (
              <p className="rounded-2xl bg-[var(--surface)] px-4 py-3 text-sm font-bold text-[var(--dim)] shadow-sm">
                Abra a dashboard pelo Telegram para entrar com sua conta e ver seu nome e foto de perfil.
              </p>
            )}

            {tab === "inicio" && auth === "authenticated" && showTemplates && !showAdmin && (
              <TemplatesPage onBack={closeTemplates} />
            )}

            {tab === "inicio" &&
              auth === "authenticated" &&
              showAdmin &&
              (profile?.role === "admin" || profile?.role === "owner") && (
                <Suspense
                  fallback={
                    <p className="rounded-[var(--radius)] bg-[var(--surface)] p-4 text-sm font-bold text-[var(--dim)] shadow-sm">
                      Carregando o Painel Admin…
                    </p>
                  }
                >
                <AdminPage
                  role={profile.role}
                  selfId={profile.id}
                  initialSection={adminSection}
                  initialChannelId={adminChannelId}
                  onBack={closeAdmin}
                  onOpenChannel={(channelId) => void openChannelFromAdmin(channelId)}
                />
                </Suspense>
              )}

            {tab === "inicio" && auth === "authenticated" && !selected && !showTemplates && !showAdmin && (
              <>
                <TemplatesEntryCard onOpen={openTemplates} />
                {(profile?.role === "admin" || profile?.role === "owner") && (
                  <AdminEntryCard onOpen={() => openAdmin()} />
                )}
                <ChannelsList
                  channels={channels}
                  loading={channelsLoading}
                  error={channelsError}
                  onRetry={() => void loadChannels()}
                  onSelect={(channel) => void openChannel(channel)}
                />
              </>
            )}

            {tab === "inicio" && auth === "authenticated" && selected && showSchedules && !showTemplates && !showAdmin && (
              <Agendamentos
                channel={selected}
                schedules={schedules}
                onBack={() => closeSchedules()}
                onChanged={refreshSchedules}
                onNewPost={() => setComposerOpen(true)}
              />
            )}

            {tab === "inicio" && auth === "authenticated" && selected && !showSchedules && !showTemplates && !showAdmin && (
              <ChannelOverview
                channel={selected}
                schedules={schedules}
                loading={detailLoading}
                onBack={() => guardDiscard(() => backToChannels())}
                onShortcut={setTab}
                onOpenSchedules={openSchedules}
                onOpenTemplates={openTemplates}
                onDisconnect={() => guardDiscard(() => void handleDisconnect())}
                disconnecting={disconnecting}
                isOwner={isChannelOwner}
              />
            )}

            {tab === "inicio" && auth !== "authenticated" && (
              <section aria-label="Início" className="flex flex-col gap-2.5">
                <h2 className="text-lg font-black text-[var(--text)]">Meus canais</h2>
                <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
                  <p className="text-sm font-semibold text-[var(--dim)]">
                    {auth === "loading"
                      ? "Entrando com sua conta do Telegram…"
                      : "Seus canais aparecem aqui depois que você abrir a dashboard pelo Telegram."}
                  </p>
                </div>
              </section>
            )}

            {auth === "authenticated" && selected && (
              <div className={tab === "legendas" ? undefined : "hidden"}>
                <LegendasTab
                  key={selected.id}
                  channel={selected}
                  loading={detailLoading}
                  onChannelUpdated={handleChannelUpdated}
                  onDirtyChange={setCaptionsDirty}
                />
              </div>
            )}
            {tab === "legendas" && !(auth === "authenticated" && selected) && (
              <Placeholder
                title="Legendas"
                text="Selecione um canal na aba Início para editar as legendas dele."
              />
            )}
            {auth === "authenticated" && selected && (
              <div className={tab === "botoes" ? undefined : "hidden"}>
                <BotoesTab
                  key={selected.id}
                  channel={selected}
                  loading={detailLoading}
                  onChannelUpdated={handleChannelUpdated}
                  onDirtyChange={setButtonsDirty}
                />
              </div>
            )}
            {tab === "botoes" && !(auth === "authenticated" && selected) && (
              <Placeholder
                title="Botões"
                text="Selecione um canal na aba Início para personalizar os botões dele."
              />
            )}
            {tab === "config" && (
              <section aria-label="Configurações" className="flex flex-col gap-3.5">
                <div>
                  <h2 className="text-lg font-black text-[var(--text)]">Configurações</h2>
                  {auth === "authenticated" && selected && (
                    <p className="mt-1.5 truncate text-sm font-semibold text-[var(--dim)]">
                      {selected.title || "Canal sem nome"}
                    </p>
                  )}
                </div>
                {auth === "authenticated" && selected ? (
                  <ChannelConfig
                    key={selected.id}
                    channel={selected}
                    loading={detailLoading}
                    isOwner={isChannelOwner}
                    onChannelUpdated={handleChannelUpdated}
                    onTransferred={() => {
                      setChannels((prev) => {
                        const next = prev.filter((c) => c.id !== selected.id);
                        channelsRef.current = next;
                        return next;
                      });
                      backToChannels();
                    }}
                  />
                ) : (
                  <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
                    <p className="text-sm font-semibold text-[var(--dim)]">
                      Selecione um canal na aba Início para ver as configurações dele.
                    </p>
                  </div>
                )}
              </section>
            )}
          </div>
        </main>

        {/* Footer do app de nutrição: pílula preta com as abas e o
            botão "+" azul separado, no canto direito. No Painel Admin
            ele some (página própria, como no mock aprovado). */}
        {!showAdmin && (
        <div className="absolute inset-x-0 bottom-0 z-40 pb-safe">
          <div className="mb-4 flex items-center gap-3 px-3.5">
            <nav
              className="flex flex-1 items-center justify-between rounded-full bg-[var(--dock)] p-2 shadow-xl ring-1 ring-[var(--dock-ring)]"
              aria-label="Navegação principal"
            >
              {TABS.map((item) => (
                <TabButton
                  key={item.id}
                  item={item}
                  active={tab === item.id}
                  onSelect={() => {
                    if (item.id === "inicio" && showAdmin) {
                      closeAdmin();
                      return;
                    }
                    if (item.id === "inicio" && showTemplates) {
                      closeTemplates();
                      return;
                    }
                    if (item.id === "inicio" && showSchedules) closeSchedules();
                    if (item.id !== "inicio") {
                      setShowTemplates(false);
                      setShowAdmin(false);
                    }
                    setTab(item.id);
                  }}
                />
              ))}
            </nav>
            {/* Ação principal: abre a janela de novo post de baixo pra cima. */}
            <button
              type="button"
              aria-label="Novo post"
              aria-haspopup="dialog"
              aria-expanded={composerOpen}
              onClick={() => setComposerOpen(true)}
              className="flex h-[72px] w-[72px] shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-white shadow-xl"
            >
              <Plus size={34} />
            </button>
          </div>
        </div>
        )}

        {pendingDiscard && (
          <div
            role="alertdialog"
            aria-modal="true"
            aria-label="Descartar alterações não salvas"
            className="fixed inset-0 z-50 flex items-end justify-center bg-black/50 p-4 sm:items-center"
            onClick={() => setPendingDiscard(null)}
          >
            <div
              className="w-full max-w-[400px] rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-2xl"
              onClick={(e) => e.stopPropagation()}
            >
              <p className="font-black text-[var(--text)]">Descartar alterações?</p>
              <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">
                Você fez alterações e ainda não salvou. Se sair agora, elas se perdem.
              </p>
              <div className="mt-5 grid grid-cols-2 gap-2">
                <button
                  type="button"
                  onClick={() => setPendingDiscard(null)}
                  className="min-h-[52px] rounded-full bg-[var(--surface-soft)] px-3 font-extrabold text-[var(--text)]"
                >
                  Continuar editando
                </button>
                <button
                  type="button"
                  onClick={() => {
                    const action = pendingDiscard;
                    setPendingDiscard(null);
                    setCaptionsDirty(false);
                    setButtonsDirty(false);
                    action();
                  }}
                  className="min-h-[52px] rounded-full bg-[var(--error-text)] font-extrabold text-white"
                >
                  Descartar
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Janela do "+": fica montada pra fechar preservar o rascunho. */}
        <PostComposerSheet
          open={composerOpen}
          authenticated={auth === "authenticated"}
          channels={channels}
          selectedChannelId={selected?.id ?? null}
          onClose={() => setComposerOpen(false)}
          onSchedulesChanged={() => void refreshSchedules()}
        />

        {/* Toasts no canto superior direito, acima das janelas. */}
        <Toaster />
      </div>
    </div>
  );
}

function TabButton({
  item,
  active,
  onSelect,
}: {
  item: (typeof TABS)[number];
  active: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      aria-label={item.label}
      aria-current={active ? "page" : undefined}
      onClick={onSelect}
      className={`flex h-16 w-16 items-center justify-center rounded-full ${
        active ? "bg-white text-[#17181c]" : "text-white/75"
      }`}
    >
      <item.icon size={28} />
    </button>
  );
}

function Placeholder({ title, text }: { title: string; text: string }) {
  return (
    <section aria-label={title} className="flex flex-col gap-2.5">
      <h2 className="text-lg font-black text-[var(--text)]">{title}</h2>
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
        <p className="text-sm font-semibold text-[var(--dim)]">{text}</p>
      </div>
    </section>
  );
}

/** Rotas /dashboard/:channelId, /dashboard/:channelId/agendamentos,
 * /templates (Meus Templates) e /admin/dash?tab=&channelId=
 * (Painel Admin, só admin/owner). */
function parseRoute(): {
  channelId: number | null;
  schedules: boolean;
  templates: boolean;
  admin: boolean;
  tab: string | null;
  adminChannelId: number | null;
} {
  const match = window.location.pathname.match(/\/dashboard\/(-?\d+)(\/agendamentos)?/);
  const params = new URLSearchParams(window.location.search);
  const adminChannelId = params.get("channelId");
  return {
    channelId: match ? Number(match[1]) : null,
    schedules: Boolean(match?.[2]),
    templates: /(^|\/)templates\/?$/.test(window.location.pathname),
    admin: /(^|\/)admin\/dash\/?$/.test(window.location.pathname),
    tab: params.get("tab"),
    adminChannelId: adminChannelId ? Number(adminChannelId) : null,
  };
}
