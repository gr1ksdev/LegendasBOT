import { useMemo } from "react";
import { EmojiRenderer } from "./EmojiRenderer";

/* Prévia formatada da legenda/post, portada da dashboard-legacy:
 * mesmo markdown que o backend recebe (*negrito*, _itálico_,
 * <u>sublinhado</u>, ~~tachado~~, ||spoiler||, `mono`, bloco de
 * código, [texto](url), citação, lista, @mention, link solto,
 * variáveis $name/$title/$link/$count e tags <tg-emoji>).
 * Seguro: o HTML é gerado a partir de texto escapado e links só
 * http/https/tg. Bloco/inline de código e links viram placeholders
 * antes das outras regras, pra formatação não vazar pra dentro
 * deles nem o _ do @username virar itálico. */

const EMOJI_RE = /(<tg-emoji\s+emoji-id="(\d+)"[^>]*>)(.*?)(<\/tg-emoji>)/gi;

function escapeHtml(text: string): string {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function sanitizeUrl(url: string): string {
  try {
    const parsed = new URL(url.replace(/&amp;/g, "&"));
    if (
      parsed.protocol === "http:" ||
      parsed.protocol === "https:" ||
      parsed.protocol === "tg:"
    ) {
      return escapeHtml(parsed.href).replace(/"/g, "&quot;");
    }
    return "#";
  } catch {
    return "#";
  }
}

function linkHtml(href: string, label: string): string {
  return `<a class="cp-a" href="${sanitizeUrl(href)}" target="_blank" rel="noopener noreferrer">${label}</a>`;
}

/** Formatação inline sobre texto já escapado (sem código/links). */
function applyInline(h: string): string {
  return h
    .replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>")
    .replace(/\*(.+?)\*/g, "<strong>$1</strong>")
    // Itálico só fora de palavra: snake_case e @username não quebram.
    .replace(/(?<![A-Za-z0-9])_(.+?)_(?![A-Za-z0-9])/g, "<em>$1</em>")
    .replace(/~~(.+?)~~/g, "<s>$1</s>")
    .replace(/\|\|(.+?)\|\|/g, '<span class="cp-spoiler">$1</span>')
    .replace(/&lt;u&gt;(.+?)&lt;\/u&gt;/g, "<u>$1</u>");
}

function mdToHtml(text: string): string {
  if (!text) return "";

  const placeholders: string[] = [];
  const stash = (html: string): string => {
    placeholders.push(html);
    return `\u0000${placeholders.length - 1}\u0000`;
  };

  let h = escapeHtml(text)
    // Bloco de código antes do mono inline, senão o ``` quebra.
    .replace(/```[^\n]*\n?([\s\S]+?)```/g, (_m, code: string) =>
      stash(`<pre class="cp-pre"><code>${code.replace(/\n$/, "")}</code></pre>`),
    )
    .replace(/`([^`\n]+)`/g, (_m, code: string) =>
      stash(`<code class="cp-icode">${code}</code>`),
    )
    // Link markdown: o rótulo pode ter formatação inline.
    .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (_m, label: string, url: string) =>
      stash(linkHtml(url, applyInline(label))),
    );

  h = applyInline(h)
    .replace(/^&gt;\s?(.+)$/gm, '<blockquote class="cp-bq">$1</blockquote>')
    .replace(/^[•-]\s?(.+)$/gm, '<li class="cp-li">$1</li>')
    // Link solto (https://…, www.… e t.me/…) vira link azul,
    // sem engolir pontuação final da frase.
    .replace(
      /(^|[\s(])((?:https?:\/\/|www\.)[^\s<]+|t\.me\/[A-Za-z0-9_+\-/]+)/g,
      (_m, before: string, raw: string) => {
        const trailing = raw.match(/[.,;:!?)]+$/)?.[0] ?? "";
        const url = trailing ? raw.slice(0, -trailing.length) : raw;
        const href = url.startsWith("http") ? url : `https://${url}`;
        return `${before}${stash(linkHtml(href, url))}${trailing}`;
      },
    )
    // @mention (mínimo de 5 após o @, como username do Telegram).
    .replace(
      /(^|[\s(])@([A-Za-z][A-Za-z0-9_]{4,})/g,
      (_m, before: string, username: string) =>
        `${before}${stash(linkHtml(`https://t.me/${username}`, `@${username}`))}`,
    )
    .replace(
      /(\$(?:name|title|link|count))\b/g,
      '<span class="cp-var">$1</span>',
    );

  return h.replace(/\u0000(\d+)\u0000/g, (_m, index: string) => placeholders[Number(index)] ?? "");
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
