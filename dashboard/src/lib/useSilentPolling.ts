import { useEffect, useRef } from "react";

/* Polling silencioso do Painel Admin: chama `tick` a cada
 * `intervalMs` sem spinner nem troca de tela. Pausa com a aba
 * oculta (document.hidden) e quando `paused` (sheet/diálogo
 * aberto, ação em andamento); ao voltar a ficar visível ou ao
 * despausar (fechar o sheet), atualiza na hora em vez de esperar
 * o próximo ciclo — dado velho atrás de sheet não fica mais um
 * intervalo inteiro na tela. Quem chama decide o que fazer com
 * erro (manter dados + sinal discreto) — o hook nunca limpa
 * estado. */

export function useSilentPolling(
  intervalMs: number,
  tick: () => void,
  options?: { enabled?: boolean; paused?: boolean },
): void {
  const tickRef = useRef(tick);
  tickRef.current = tick;
  const paused = Boolean(options?.paused);
  const pausedRef = useRef(paused);
  pausedRef.current = paused;
  const enabled = options?.enabled !== false;
  // Só a transição pausado -> despausado dispara refresh imediato;
  // montar já despausado não (a carga inicial é de quem chama).
  const wasPausedRef = useRef(paused);

  useEffect(() => {
    if (!enabled) return;
    const run = () => {
      if (document.hidden || pausedRef.current) return;
      tickRef.current();
    };
    const timer = window.setInterval(run, intervalMs);
    const onVisibility = () => {
      if (!document.hidden) run();
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [enabled, intervalMs]);

  useEffect(() => {
    const wasPaused = wasPausedRef.current;
    wasPausedRef.current = paused;
    if (enabled && wasPaused && !paused && !document.hidden) {
      tickRef.current();
    }
  }, [enabled, paused]);
}
