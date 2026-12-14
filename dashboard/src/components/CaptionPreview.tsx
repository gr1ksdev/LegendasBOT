import { useMemo } from "react";
import { EmojiRenderer } from "./EmojiRenderer";

/* Prévia formatada da legenda, portada da dashboard-legacy:
 * mesmo markdown que o backend recebe (*negrito*, _itálico_,
 * ~~tachado~~, ||spoiler||, `mono`, <u>, [texto](url), citação,
 * lista, variáveis $name/$title/$link/$count e tags <tg-emoji>).
 * O HTML é gerado a partir de texto escapado; links só http/https. */

const EMOJI_RE = /(<tg-emoji\s+emoji-id="(\d+)"[^>]*>)(.*?)(<\/tg-emoji>)/gi;

function sanitizeUrl(url: string): string {
  try {
    const parsed = new URL(url);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") return parsed.href;
    return "#";
  } catch {
    return "#";
  }
}

function mdToHtml(text: string): string {
  if (!text) return "";

  let h = text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    // Bloco de código antes do mono inline, senão o ``` quebra.
    .replace(/```\n?([\s\S]+?)```/g, '<pre class="cp-pre"><code>$1</code></pre>')
    .replace(/\*(.+?)\*/g, "<strong>$1</strong>")
    .replace(/_(.+?)_/g, "<em>$1</em>")
    .replace(/~~(.+?)~~/g, "<s>$1</s>")
    .replace(/\|\|(.+?)\|\|/g, '<span class="cp-spoiler">$1</span>')
    .replace(/`([^`\n]+)`/g, '<code class="cp-icode">$1</code>')
    .replace(/&lt;u&gt;(.+?)&lt;\/u&gt;/g, "<u>$1</u>")
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_m, label: string, url: string) =>
      `<a class="cp-a" href="${sanitizeUrl(url)}" target="_blank" rel="noopener noreferrer">${label}</a>`,
    )
    .replace(/^&gt;\s?(.+)$/gm, '<blockquote class="cp-bq">$1</blockquote>')
    .replace(/^•\s?(.+)$/gm, '<li class="cp-li">$1</li>');

  h = h.replace(
    /(\$(?:name|title|link|count))\b/g,
    '<span class="cp-var">$1</span>',
  );
  h = h.replace(
    /(^|[^"'])(https?:\/\/t\.me\/[a-zA-Z0-9_/-]+)/g,
    '$1<a class="cp-a" href="$2" target="_blank" rel="noopener noreferrer">$2</a>',
  );
  return h;
}

type Segment =
  | { type: "html"; html: string }
  | { type: "emoji"; id: string; char: string };

function tokenize(text: string): Segment[] {
  if (!text) return [];
  const segments: Segment[] = [];
  let last = 0;
  EMOJI_RE.lastIndex = 0;
  for (;;) {
    const m = EMOJI_RE.exec(text);
    if (!m) break;
    if (m.index > last) segments.push({ type: "html", html: text.slice(last, m.index) });
    segments.push({ type: "emoji", id: m[2], char: m[3] });
    last = m.index + m[0].length;
  }
  if (last < text.length) segments.push({ type: "html", html: text.slice(last) });
  return segments;
}

export function CaptionPreview({
  text,
  emptyText = "Toque para adicionar a legenda…",
}: {
  text: string;
  emptyText?: string;
}) {
  const segments = useMemo(() => tokenize(text), [text]);

  if (!text.trim()) {
    return <span className="font-semibold text-[var(--dim)]">{emptyText}</span>;
  }
  return (
    <span className="cp-bubble">
      {segments.map((seg, i) =>
        seg.type === "emoji" ? (
          <EmojiRenderer key={`e${i}`} emojiId={seg.id} fallbackChar={seg.char} />
        ) : (
          <span key={`h${i}`} dangerouslySetInnerHTML={{ __html: mdToHtml(seg.html) }} />
        ),
      )}
    </span>
  );
}
