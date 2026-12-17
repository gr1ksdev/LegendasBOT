import { useEffect, useState } from "react";
import { fetchWithTimeout } from "../api/client";

/* Mesmo emoji aparece várias vezes na tela: uma busca só por id,
 * compartilhada (blob em cache, object URL por componente). */
const emojiCache = new Map<string, Promise<{ blob: Blob; contentType: string }>>();
/** Teto LRU: cada entrada guarda o blob do emoji; sem teto, uma
 * sessão longa com muitos emojis customizados crescia sem limite. */
const EMOJI_CACHE_MAX_ENTRIES = 128;

function loadEmoji(emojiId: string): Promise<{ blob: Blob; contentType: string }> {
  let pending = emojiCache.get(emojiId);
  if (pending) {
    // LRU: hit renova a posição (Map preserva ordem de inserção).
    emojiCache.delete(emojiId);
    emojiCache.set(emojiId, pending);
    return pending;
  }
  if (!pending) {
    pending = fetchWithTimeout(`/api/emoji/${emojiId}`, { credentials: "same-origin" }).then(
      async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const contentType = res.headers.get("Content-Type") || "";
        return { blob: await res.blob(), contentType };
      },
    );
    if (emojiCache.size >= EMOJI_CACHE_MAX_ENTRIES) {
      const oldest = emojiCache.keys().next().value;
      if (oldest !== undefined) emojiCache.delete(oldest);
    }
    emojiCache.set(emojiId, pending);
    pending.catch(() => {
      if (emojiCache.get(emojiId) === pending) emojiCache.delete(emojiId);
    });
  }
  return pending;
}

interface Props {
  emojiId: string;
  size?: number;
  /** Caractere alternativo dentro da tag <tg-emoji>, se houver. */
  fallbackChar?: string;
}

/* Emoji personalizado vindo de /api/emoji/:id.
 * .webm vira <video>, .webp/imagem vira <img>. O .tgs (Lottie
 * animado) da legacy exigia a lib lottie-web, que ficou fora da
 * nova dashboard para manter o bundle enxuto — nesses casos mostra
 * o caractere alternativo da tag ou um marcador discreto. O texto
 * salvo não muda: a tag continua intacta na legenda. */
export function EmojiRenderer({ emojiId, size = 22, fallbackChar }: Props) {
  const [blobUrl, setBlobUrl] = useState<string | null>(null);
  const [kind, setKind] = useState<"loading" | "video" | "image" | "fallback">("loading");

  useEffect(() => {
    if (!emojiId) {
      setKind("fallback");
      return;
    }
    let cancelled = false;
    let objectUrl: string | null = null;

    loadEmoji(emojiId)
      .then(({ blob, contentType }) => {
        if (cancelled) return;
        if (contentType.includes("tgsticker")) {
          setKind("fallback");
        } else if (contentType.startsWith("image/")) {
          objectUrl = URL.createObjectURL(blob);
          setBlobUrl(objectUrl);
          setKind("image");
        } else {
          objectUrl = URL.createObjectURL(
            contentType.startsWith("video/") ? blob : new Blob([blob], { type: "video/webm" }),
          );
          setBlobUrl(objectUrl);
          setKind("video");
        }
      })
      .catch(() => {
        if (!cancelled) setKind("fallback");
      });

    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [emojiId]);

  const style: React.CSSProperties = {
    width: size,
    height: size,
    display: "inline-flex",
    alignItems: "center",
    justifyContent: "center",
    flexShrink: 0,
    verticalAlign: "middle",
    margin: "0 1px",
    fontSize: size * 0.72,
    lineHeight: 1,
  };

  if (kind === "video" && blobUrl) {
    return (
      <span style={style} aria-hidden>
        <video
          src={blobUrl}
          autoPlay
          loop
          muted
          playsInline
          style={{ width: size, height: size }}
          onError={() => setKind("fallback")}
        />
      </span>
    );
  }
  if (kind === "image" && blobUrl) {
    return (
      <span style={style} aria-hidden>
        <img
          src={blobUrl}
          alt=""
          style={{ width: size, height: size }}
          onError={() => setKind("fallback")}
        />
      </span>
    );
  }
  const char = fallbackChar?.trim();
  return (
    <span style={style} aria-hidden className="text-[var(--dim)]">
      {kind === "loading" ? "⋯" : char || "◆"}
    </span>
  );
}
