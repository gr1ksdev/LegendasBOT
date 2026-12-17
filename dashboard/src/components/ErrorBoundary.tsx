import { Component, type ReactNode } from "react";

/* Rede de segurança: erro de render não deixa a tela branca.
 * Mostra saída (recarregar) e reporta pelo mesmo canal do main.tsx. */
export class ErrorBoundary extends Component<
  { children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false };

  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true };
  }

  componentDidCatch(error: Error): void {
    console.error("[ErrorBoundary]", error.message, error.stack);
    try {
      const body = JSON.stringify({
        message: error.message || "",
        stack: error.stack || "",
        url: window.location.href,
        userAgent: navigator.userAgent,
      });
      navigator.sendBeacon?.("/api/log/client-error", body);
    } catch {
      /* best effort */
    }
  }

  render(): ReactNode {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="flex min-h-dvh items-center justify-center bg-[var(--bg)] p-6">
        <div className="w-full max-w-[400px] rounded-[var(--radius)] bg-[var(--surface)] p-6 text-center shadow-sm">
          <p className="text-lg font-black text-[var(--text)]">Algo deu errado</p>
          <p className="mt-2 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            A dashboard encontrou um erro inesperado. Recarregar costuma resolver; se
            continuar, feche e abra de novo pelo bot.
          </p>
          <button
            type="button"
            onClick={() => window.location.reload()}
            className="mt-5 min-h-[52px] w-full rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)]"
          >
            Recarregar
          </button>
        </div>
      </div>
    );
  }
}
