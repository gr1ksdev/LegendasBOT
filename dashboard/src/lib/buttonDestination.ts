/* Destino de botão (extras do post e botões do canal), regra
 * validada no mock: aceita link formatado ou @username com no
 * mínimo 5 caracteres depois do @ (salva https://t.me/username).
 * Inválido é só a caixa vermelha, sem texto de erro; vazio é normal
 * (mas não salva). Ao editar um t.me/username salvo, mostra
 * @username de volta. */

export type DestinationState = "empty" | "valid" | "invalid";

/** Username do Telegram: começa com letra, 5+ caracteres [A-Za-z0-9_]. */
const USERNAME_RE = /^[A-Za-z][A-Za-z0-9_]{4,}$/;

/** Hostname de link formatado: rótulos válidos e TLD com 2+ letras,
 * ou IPv4. "abc" e "a.b" não são link; "exemplo.com" é. */
function validHostname(hostname: string): boolean {
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(hostname)) {
    return hostname.split(".").every((part) => Number(part) <= 255);
  }
  if (hostname === "localhost") return true;
  const labels = hostname.split(".");
  if (labels.length < 2) return false;
  if (!/^[A-Za-z]{2,}$/.test(labels[labels.length - 1])) return false;
  return labels.every((label) => /^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$/.test(label));
}

/** Normaliza o destino digitado para a URL salva, ou null se inválido. */
export function normalizeDestination(raw: string): string | null {
  const value = raw.trim();
  if (!value || /\s/.test(value)) return null;

  // @username -> https://t.me/username (mínimo de 5 após o @).
  if (value.startsWith("@")) {
    const username = value.slice(1);
    return USERNAME_RE.test(username) ? `https://t.me/${username}` : null;
  }

  // t.me/... e telegram.me/... sem esquema viram link https.
  const lower = value.toLowerCase();
  let candidate = value;
  if (lower.startsWith("t.me/")) candidate = `https://t.me/${value.slice(5).replace(/^\/+/, "")}`;
  else if (lower.startsWith("telegram.me/"))
    candidate = `https://t.me/${value.slice("telegram.me/".length).replace(/^\/+/, "")}`;
  else if (!value.includes("://") && !lower.startsWith("tg:") && value.includes("."))
    candidate = `https://${value}`;

  let parsed: URL;
  try {
    parsed = new URL(candidate);
  } catch {
    return null;
  }
  if (parsed.protocol === "tg:") {
    return parsed.hostname || parsed.pathname.replace(/\//g, "") ? candidate : null;
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
  if (!validHostname(parsed.hostname)) return null;

  // t.me precisa de destino: username válido, convite (+hash) ou
  // username/post. t.me/ab (username curto demais) não vale.
  if (parsed.hostname === "t.me" || parsed.hostname === "telegram.me") {
    const segments = parsed.pathname.split("/").filter(Boolean);
    if (segments.length === 0) return null;
    const [first] = segments;
    if (!first.startsWith("+") && !USERNAME_RE.test(first)) return null;
    parsed.hostname = "t.me";
    parsed.protocol = "https:";
    return parsed.href;
  }
  return parsed.href;
}

export function destinationState(raw: string): DestinationState {
  if (!raw.trim()) return "empty";
  return normalizeDestination(raw) ? "valid" : "invalid";
}

export function isValidDestination(raw: string): boolean {
  return destinationState(raw) === "valid";
}

/** Como mostrar um destino salvo ao editar: t.me/username volta
 * para @username; convite, post específico e demais links ficam URL. */
export function displayDestination(saved: string): string {
  const value = saved.trim();
  const match = value.match(/^(?:https?:\/\/)?(?:t\.me|telegram\.me)\/([A-Za-z][A-Za-z0-9_]{4,})\/?$/i);
  return match ? `@${match[1]}` : value;
}
