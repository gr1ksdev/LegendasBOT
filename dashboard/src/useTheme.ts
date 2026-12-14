import { useCallback, useEffect, useState } from "react";

// Theme preference: "light" | "dark" | "system" (follow the device).
// Persisted in localStorage and mirrored onto <html> as data-theme (the
// preference) and data-resolved-theme (the effective light/dark), which
// theme.css keys its tokens on. The inline script in index.html sets the
// same attributes before first paint so the app never flashes the wrong
// theme on open.

export type ThemePref = "light" | "dark" | "system";
export type ResolvedTheme = "light" | "dark";

const STORAGE_KEY = "legendasbot-theme";

export function readStoredPref(): ThemePref {
  try {
    const value = localStorage.getItem(STORAGE_KEY);
    return value === "light" || value === "dark" || value === "system" ? value : "system";
  } catch {
    return "system";
  }
}

export function resolveTheme(pref: ThemePref): ResolvedTheme {
  if (pref !== "system") return pref;
  try {
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  } catch {
    return "light";
  }
}

function applyToDocument(pref: ThemePref, resolved: ResolvedTheme) {
  document.documentElement.dataset.theme = pref;
  document.documentElement.dataset.resolvedTheme = resolved;
  document.documentElement.style.background = "";
}

export function useTheme() {
  const [pref, setPrefState] = useState<ThemePref>(() => readStoredPref());
  const [resolved, setResolved] = useState<ResolvedTheme>(() => resolveTheme(readStoredPref()));

  useEffect(() => {
    const apply = () => {
      const next = resolveTheme(pref);
      setResolved(next);
      applyToDocument(pref, next);
    };
    apply();
    if (pref === "system") {
      const mq = window.matchMedia("(prefers-color-scheme: dark)");
      mq.addEventListener("change", apply);
      return () => mq.removeEventListener("change", apply);
    }
    return undefined;
  }, [pref]);

  const setPref = useCallback((next: ThemePref) => {
    setPrefState(next);
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // Storage unavailable (private mode): the choice still applies
      // for this session.
    }
  }, []);

  return { pref, setPref, resolved, isDark: resolved === "dark" };
}

/** Reactive dark-mode flag for components that pick colors in JS (SVG rings). */
export function useIsDark(): boolean {
  const [dark, setDark] = useState<boolean>(
    () =>
      document.documentElement.dataset.resolvedTheme === "dark" ||
      (document.documentElement.dataset.resolvedTheme == null &&
        resolveTheme(readStoredPref()) === "dark"),
  );
  useEffect(() => {
    const sync = () => setDark(document.documentElement.dataset.resolvedTheme === "dark");
    sync();
    const observer = new MutationObserver(sync);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-resolved-theme"],
    });
    return () => observer.disconnect();
  }, []);
  return dark;
}
