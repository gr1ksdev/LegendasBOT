import { useCallback, useEffect, useRef, useState } from "react";
import {
  Bold,
  ChevronDown,
  Code,
  Copy,
  Eraser,
  EyeOff,
  Italic,
  Link2,
  List,
  Quote,
  Redo2,
  Strikethrough,
  Terminal,
  Underline,
  Undo2,
} from "lucide-react";
import { fetchEmojiHistory, getCachedEmojiHistory } from "../api/emoji";
import { EmojiRenderer } from "./EmojiRenderer";

/* Editor rico portado da dashboard-legacy, reestilizado no padrão
 * do app de nutrição. O formato salvo é o mesmo markdown/entities
 * que o backend já recebe — nada muda no texto gravado. */

interface Props {
  value: string;
  onChange: (val: string) => void;
  rows?: number;
  placeholder?: string;
  ariaLabel: string;
}

interface HistoryEntry {
  text: string;
  selStart: number;
  selEnd: number;
}

const FORMATS = [
  { key: "bold", icon: Bold, label: "Negrito", wrap: ["*", "*"], placeholder: "negrito" },
  { key: "italic", icon: Italic, label: "Itálico", wrap: ["_", "_"], placeholder: "itálico" },
  { key: "underline", icon: Underline, label: "Sublinhado", wrap: ["<u>", "</u>"], placeholder: "sublinhado" },
  { key: "strike", icon: Strikethrough, label: "Tachado", wrap: ["~~", "~~"], placeholder: "tachado" },
  { key: "mono", icon: Code, label: "Monoespaço", wrap: ["`", "`"], placeholder: "código" },
  { key: "spoiler", icon: EyeOff, label: "Spoiler", wrap: ["||", "||"], placeholder: "spoiler" },
] as const;

export function RichTextEditor({ value, onChange, rows = 6, placeholder, ariaLabel }: Props) {
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const [history, setHistory] = useState<HistoryEntry[]>([{ text: value, selStart: 0, selEnd: 0 }]);
  const [historyIdx, setHistoryIdx] = useState(0);
  const historyIdxRef = useRef(0);
  const [showMore, setShowMore] = useState(false);
  const [linkMode, setLinkMode] = useState(false);
  const [linkUrl, setLinkUrl] = useState("");
  const [linkText, setLinkText] = useState("");
  const [recentEmojiIds, setRecentEmojiIds] = useState<string[]>(getCachedEmojiHistory());

  useEffect(() => {
    let cancelled = false;
    void fetchEmojiHistory().then((ids) => {
      if (!cancelled && ids.length > 0) setRecentEmojiIds(ids);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  const pushHistory = useCallback((text: string, selStart: number, selEnd: number) => {
    const idx = historyIdxRef.current;
    setHistory((prev) => {
      const next = [...prev.slice(0, idx + 1), { text, selStart, selEnd }];
      return next.length > 50 ? next.slice(next.length - 50) : next;
    });
    historyIdxRef.current = Math.min(idx + 1, 49);
    setHistoryIdx(historyIdxRef.current);
  }, []);

  const replaceSelection = useCallback(
    (build: (selected: string) => { inserted: string; selStart: number; selEnd: number }) => {
      const ta = textareaRef.current;
      if (!ta) return;
      const start = ta.selectionStart;
      const end = ta.selectionEnd;
      const { inserted, selStart, selEnd } = build(value.substring(start, end));
      const newValue = value.substring(0, start) + inserted + value.substring(end);
      onChange(newValue);
      pushHistory(newValue, start + selStart, start + selEnd);
      requestAnimationFrame(() => {
        ta.focus();
        ta.selectionStart = start + selStart;
        ta.selectionEnd = start + selEnd;
      });
    },
    [value, onChange, pushHistory],
  );

  const applyFormat = useCallback(
    (before: string, after: string, placeholderText: string) =>
      replaceSelection((selected) => {
        const text = selected || placeholderText;
        return {
          inserted: before + text + after,
          selStart: before.length,
          selEnd: before.length + text.length,
        };
      }),
    [replaceSelection],
  );

  const insertCodeBlock = useCallback(
    () =>
      replaceSelection((selected) => {
        const text = selected || "código aqui";
        return { inserted: "```\n" + text + "\n```", selStart: 4, selEnd: 4 + text.length };
      }),
    [replaceSelection],
  );

  const insertQuote = useCallback(
    () =>
      replaceSelection((selected) => {
        const text = (selected || "citação").split("\n").map((l) => "> " + l).join("\n");
        return { inserted: text, selStart: 0, selEnd: text.length };
      }),
    [replaceSelection],
  );

  const insertList = useCallback(
    () =>
      replaceSelection((selected) => {
        const text = selected
          ? selected.split("\n").map((l) => "• " + l).join("\n")
          : "• item 1\n• item 2\n• item 3";
        return { inserted: text, selStart: 0, selEnd: text.length };
      }),
    [replaceSelection],
  );

  const insertEmoji = useCallback(
    (emojiId: string) =>
      replaceSelection(() => {
        const tag = `<tg-emoji emoji-id="${emojiId}"> </tg-emoji>`;
        return { inserted: tag, selStart: tag.length, selEnd: tag.length };
      }),
    [replaceSelection],
  );

  const clearFormatting = useCallback(() => {
    const ta = textareaRef.current;
    if (!ta || ta.selectionStart === ta.selectionEnd) return;
    replaceSelection((selected) => {
      const text = selected
        .replace(/\*(.*?)\*/g, "$1")
        .replace(/_(.*?)_/g, "$1")
        .replace(/~~(.*?)~~/g, "$1")
        .replace(/\|\|(.*?)\|\|/g, "$1")
        .replace(/`([^`]+)`/g, "$1")
        .replace(/<u>(.*?)<\/u>/g, "$1")
        .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
        .replace(/^> /gm, "")
        .replace(/^• /gm, "");
      return { inserted: text, selStart: 0, selEnd: text.length };
    });
  }, [replaceSelection]);

  const openLinkPanel = useCallback(() => {
    const ta = textareaRef.current;
    setLinkText(ta ? value.substring(ta.selectionStart, ta.selectionEnd) : "");
    setLinkUrl("");
    setLinkMode(true);
  }, [value]);

  const applyLink = useCallback(() => {
    const displayText = linkText.trim() || "texto";
    const url = linkUrl.trim() || "https://";
    replaceSelection(() => {
      const link = `[${displayText}](${url})`;
      return { inserted: link, selStart: 0, selEnd: link.length };
    });
    setLinkMode(false);
    setLinkUrl("");
    setLinkText("");
  }, [linkText, linkUrl, replaceSelection]);

  const restore = useCallback(
    (entry: HistoryEntry, idx: number) => {
      onChange(entry.text);
      historyIdxRef.current = idx;
      setHistoryIdx(idx);
      const ta = textareaRef.current;
      if (ta) {
        requestAnimationFrame(() => {
          ta.focus();
          ta.selectionStart = entry.selStart;
          ta.selectionEnd = entry.selEnd;
        });
      }
    },
    [onChange],
  );

  const undo = useCallback(() => {
    if (historyIdx <= 0) return;
    const prev = history[historyIdx - 1];
    if (prev) restore(prev, historyIdx - 1);
  }, [history, historyIdx, restore]);

  const redo = useCallback(() => {
    if (historyIdx >= history.length - 1) return;
    const next = history[historyIdx + 1];
    if (next) restore(next, historyIdx + 1);
  }, [history, historyIdx, restore]);

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (!(e.ctrlKey || e.metaKey)) return;
    const key = e.key.toLowerCase();
    if (key === "z") {
      e.preventDefault();
      if (e.shiftKey) redo();
      else undo();
    } else if (key === "b") {
      e.preventDefault();
      applyFormat("*", "*", "negrito");
    } else if (key === "i") {
      e.preventDefault();
      applyFormat("_", "_", "itálico");
    } else if (key === "u") {
      e.preventDefault();
      applyFormat("<u>", "</u>", "sublinhado");
    } else if (key === "k") {
      e.preventDefault();
      openLinkPanel();
    }
  };

  const toolBtn =
    "flex h-10 w-9 shrink-0 items-center justify-center rounded-full text-[var(--dim)] active:scale-90 disabled:opacity-30";
  const toolBtnActive = "bg-[var(--surface-soft)] text-[var(--accent)]";

  return (
    <div className="overflow-hidden rounded-[18px] border border-[var(--border)] bg-[var(--surface-soft)] focus-within:border-[var(--accent)]">
      <div
        role="toolbar"
        aria-label="Formatação"
        className="flex flex-wrap items-center gap-0.5 border-b border-[var(--border)] px-1.5 py-1"
      >
        {FORMATS.map((f) => (
          <button
            key={f.key}
            type="button"
            title={f.label}
            aria-label={f.label}
            className={toolBtn}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => applyFormat(f.wrap[0], f.wrap[1], f.placeholder)}
          >
            <f.icon size={18} />
          </button>
        ))}
        <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-[var(--border)]" />
        <button
          type="button"
          title="Bloco de código"
          aria-label="Bloco de código"
          className={toolBtn}
          onMouseDown={(e) => e.preventDefault()}
          onClick={insertCodeBlock}
        >
          <Terminal size={18} />
        </button>
        <button
          type="button"
          title="Link"
          aria-label="Inserir link"
          aria-expanded={linkMode}
          className={`${toolBtn} ${linkMode ? toolBtnActive : ""}`}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => (linkMode ? setLinkMode(false) : openLinkPanel())}
        >
          <Link2 size={18} />
        </button>
        <button
          type="button"
          title="Mais opções"
          aria-label="Mais opções de formatação"
          aria-expanded={showMore}
          className={`${toolBtn} ml-auto ${showMore ? toolBtnActive : ""}`}
          onClick={() => setShowMore((v) => !v)}
        >
          <ChevronDown size={18} className={showMore ? "rotate-180 transition-transform" : "transition-transform"} />
        </button>
      </div>

      {showMore && (
        <div role="toolbar" aria-label="Mais formatação" className="flex flex-wrap items-center gap-0.5 border-b border-[var(--border)] px-1.5 py-1">
          <button type="button" title="Lista" aria-label="Lista" className={toolBtn} onMouseDown={(e) => e.preventDefault()} onClick={insertList}>
            <List size={18} />
          </button>
          <button type="button" title="Citação" aria-label="Citação" className={toolBtn} onMouseDown={(e) => e.preventDefault()} onClick={insertQuote}>
            <Quote size={18} />
          </button>
          <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-[var(--border)]" />
          <button type="button" title="Desfazer" aria-label="Desfazer" className={toolBtn} disabled={historyIdx <= 0} onMouseDown={(e) => e.preventDefault()} onClick={undo}>
            <Undo2 size={18} />
          </button>
          <button type="button" title="Refazer" aria-label="Refazer" className={toolBtn} disabled={historyIdx >= history.length - 1} onMouseDown={(e) => e.preventDefault()} onClick={redo}>
            <Redo2 size={18} />
          </button>
          <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-[var(--border)]" />
          <button type="button" title="Limpar formatação" aria-label="Limpar formatação" className={toolBtn} onMouseDown={(e) => e.preventDefault()} onClick={clearFormatting}>
            <Eraser size={18} />
          </button>
          <button
            type="button"
            title="Copiar tudo"
            aria-label="Copiar tudo"
            className={toolBtn}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => void navigator.clipboard?.writeText(value)}
          >
            <Copy size={18} />
          </button>
        </div>
      )}

      {linkMode && (
        <div className="flex flex-col gap-2 border-b border-[var(--border)] bg-[var(--surface)] px-3.5 py-3">
          <p className="flex items-center gap-1.5 text-sm font-extrabold text-[var(--accent)]">
            <Link2 size={15} /> Inserir link
          </p>
          <label className="flex flex-col gap-1 text-xs font-bold text-[var(--dim)]">
            Texto
            <input
              value={linkText}
              onChange={(e) => setLinkText(e.target.value)}
              placeholder="texto do link"
              className="min-h-[48px] rounded-[14px] border border-[var(--border)] bg-[var(--surface-soft)] px-3 text-base font-semibold text-[var(--text)] outline-none focus:border-[var(--accent)]"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs font-bold text-[var(--dim)]">
            URL
            <input
              value={linkUrl}
              onChange={(e) => setLinkUrl(e.target.value)}
              placeholder="https://"
              inputMode="url"
              className="min-h-[48px] rounded-[14px] border border-[var(--border)] bg-[var(--surface-soft)] px-3 text-base font-semibold text-[var(--text)] outline-none focus:border-[var(--accent)]"
            />
          </label>
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => setLinkMode(false)}
              className="min-h-[48px] rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)]"
            >
              Cancelar
            </button>
            <button
              type="button"
              onClick={applyLink}
              className="min-h-[48px] rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)]"
            >
              Inserir
            </button>
          </div>
        </div>
      )}

      <textarea
        ref={textareaRef}
        aria-label={ariaLabel}
        value={value}
        onChange={(e) => {
          onChange(e.target.value);
          pushHistory(e.target.value, e.target.selectionStart, e.target.selectionEnd);
        }}
        onKeyDown={handleKeyDown}
        rows={rows}
        placeholder={placeholder}
        spellCheck={false}
        className="block w-full resize-y bg-transparent px-4 py-3.5 font-mono text-base leading-relaxed text-[var(--text)] outline-none placeholder:text-[var(--dim)]"
      />

      {recentEmojiIds.length > 0 && (
        <div aria-label="Emojis recentes" className="flex max-h-[52px] flex-wrap gap-0.5 overflow-y-auto border-t border-[var(--border)] px-2 py-1.5">
          {recentEmojiIds.slice(-30).map((id) => (
            <button
              key={id}
              type="button"
              title="Inserir emoji"
              aria-label="Inserir emoji recente"
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full active:scale-90"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => insertEmoji(id)}
            >
              <EmojiRenderer emojiId={id} size={22} />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
