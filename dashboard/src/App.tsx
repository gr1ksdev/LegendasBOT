import { useEffect, useState } from "react";
import { Captions, Home, LayoutGrid, Moon, Plus, Settings, Sun } from "lucide-react";
import { login } from "./api/auth";
import { UserAvatar, fullName } from "./components/UserAvatar";
import { PostComposerSheet } from "./components/PostComposerSheet";
import { useTheme, type ThemePref } from "./useTheme";
import "./types";

/* Nova dashboard do LegendasBOT — casca visual do app de nutrição
 * aprovado (design system, proporções, temas e footer de abas).
 * Passo atual: só nome e foto de perfil do Telegram funcionando.
 * Canais, legendas, botões e admin entram nos próximos passos;
 * a dashboard anterior está em dashboard-legacy/. */

type Tab = "inicio" | "legendas" | "botoes" | "config";

const TABS: { id: Tab; label: string; icon: typeof Home }[] = [
  { id: "inicio", label: "Início", icon: Home },
  { id: "legendas", label: "Legendas", icon: Captions },
  { id: "botoes", label: "Botões", icon: LayoutGrid },
  { id: "config", label: "Configurações", icon: Settings },
];

interface Profile {
  name: string;
  username: string;
  photoUrl?: string;
  role?: string;
}

type AuthState = "loading" | "authenticated" | "guest" | "error" | "blacklisted";

/** Canal da rota /dashboard/:channelId, quando a dashboard é aberta
 * direto num canal. */
function routeChannelId(): number | null {
  const match = window.location.pathname.match(/\/dashboard\/(-?\d+)/);
  return match ? Number(match[1]) : null;
}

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
  const { pref: themePref, setPref: setThemePref, isDark } = useTheme();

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
          name:
            fullName(res.data?.first_name, res.data?.last_name) ||
            fullName(tgUser.first_name, tgUser.last_name) ||
            "Usuário",
          username: res.data?.username || (tgUser.username ? `@${tgUser.username}` : ""),
          photoUrl: res.data?.photo_url || tgUser.photo_url,
          role: res.data?.role,
        });
        setAuth("authenticated");
        tg?.CloudStorage?.setItem("initData", initData);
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

  const displayName = profile?.name ?? "Convidado";

  return (
    <div className="bg-[var(--backdrop)] sm:flex sm:min-h-dvh sm:items-center sm:justify-center sm:py-6">
      <div className="relative mx-auto flex h-dvh w-full max-w-[430px] flex-col overflow-hidden bg-[var(--bg)] sm:h-[min(900px,calc(100dvh-3rem))] sm:rounded-[2.6rem] sm:shadow-2xl sm:ring-1 sm:ring-black/15">
        <main className="flex-1 overflow-y-auto pb-28 pt-safe">
          <div className="flex flex-col gap-5 px-5 pt-3">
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
                onClick={() => setTab("config")}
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

            {tab === "inicio" && (
              <section aria-label="Início" className="flex flex-col gap-2.5">
                <h2 className="text-lg font-black text-[var(--text)]">Meus canais</h2>
                <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
                  <p className="font-extrabold text-[var(--text)]">Nova dashboard em construção</p>
                  <p className="mt-1 text-sm font-semibold text-[var(--dim)]">
                    Esta é a nova base visual. A lista de canais entra no próximo passo — por enquanto,
                    seu nome e foto do Telegram já estão ligados.
                  </p>
                  {profile?.username && (
                    <p className="mt-3 text-sm font-bold text-[var(--dim)]">
                      {profile.username}
                      {profile.role && profile.role !== "user" ? ` · ${profile.role}` : ""}
                    </p>
                  )}
                </div>
              </section>
            )}

            {tab === "legendas" && (
              <Placeholder
                title="Legendas"
                text="A edição da legenda padrão e do New Pack entra aqui, num próximo passo."
              />
            )}
            {tab === "botoes" && (
              <Placeholder
                title="Botões"
                text="A adição e personalização dos botões do canal entra aqui, num próximo passo."
              />
            )}
            {tab === "config" && (
              <section aria-label="Configurações" className="flex flex-col gap-2.5">
                <h2 className="text-lg font-black text-[var(--text)]">Configurações</h2>
                <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
                  <p className="font-extrabold text-[var(--text)]">Tema</p>
                  <p className="mt-1 text-sm font-semibold text-[var(--dim)]">
                    Claro, escuro ou seguindo o aparelho.
                  </p>
                  <div className="mt-4 grid grid-cols-3 gap-2" role="group" aria-label="Tema">
                    {(
                      [
                        { id: "light", label: "Claro" },
                        { id: "dark", label: "Escuro" },
                        { id: "system", label: "Sistema" },
                      ] as { id: ThemePref; label: string }[]
                    ).map((option) => (
                      <button
                        key={option.id}
                        type="button"
                        aria-pressed={themePref === option.id}
                        onClick={() => setThemePref(option.id)}
                        className={`min-h-[48px] rounded-full font-extrabold ${
                          themePref === option.id
                            ? "bg-[var(--accent)] text-[var(--on-accent)]"
                            : "bg-[var(--surface-soft)] text-[var(--text)]"
                        }`}
                      >
                        {option.label}
                      </button>
                    ))}
                  </div>
                </div>
                <Placeholder
                  title="Canal"
                  text="As configurações do canal selecionado entram aqui, num próximo passo."
                />
              </section>
            )}
          </div>
        </main>

        {/* Footer de abas do app de nutrição: pílula preta fixa. */}
        <div className="absolute inset-x-0 bottom-0 z-40 pb-safe">
          <div className="mb-3 px-4">
            <nav
              className="flex items-center justify-between rounded-full bg-[var(--dock)] p-1.5 shadow-xl ring-1 ring-[var(--dock-ring)]"
              aria-label="Navegação principal"
            >
              {TABS.slice(0, 2).map((item) => (
                <TabButton key={item.id} item={item} active={tab === item.id} onSelect={() => setTab(item.id)} />
              ))}
              {/* Ação principal: botão "+" azul no centro do footer,
                  abre a janela de novo post de baixo pra cima. */}
              <button
                type="button"
                aria-label="Novo post"
                aria-haspopup="dialog"
                aria-expanded={composerOpen}
                onClick={() => setComposerOpen(true)}
                className="-my-2.5 flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-white shadow-xl ring-4 ring-[var(--bg)]"
              >
                <Plus size={30} />
              </button>
              {TABS.slice(2).map((item) => (
                <TabButton key={item.id} item={item} active={tab === item.id} onSelect={() => setTab(item.id)} />
              ))}
            </nav>
          </div>
        </div>

        {composerOpen && (
          <PostComposerSheet
            authenticated={auth === "authenticated"}
            routeChannelId={routeChannelId()}
            onClose={() => setComposerOpen(false)}
          />
        )}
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
      className={`flex h-14 w-14 items-center justify-center rounded-full ${
        active ? "bg-white text-[#17181c]" : "text-white/75"
      }`}
    >
      <item.icon size={26} />
    </button>
  );
}

function Placeholder({ title, text }: { title: string; text: string }) {
  return (
    <section aria-label={title} className="flex flex-col gap-2.5">
      <h2 className="text-lg font-black text-[var(--text)]">{title}</h2>
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
        <p className="text-sm font-semibold text-[var(--dim)]">{text}</p>
      </div>
    </section>
  );
}
