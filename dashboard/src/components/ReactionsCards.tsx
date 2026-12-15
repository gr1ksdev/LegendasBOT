import { useEffect, useRef, useState } from "react";
import { Check, Heart, Plus, Shuffle, SmilePlus, X } from "lucide-react";
import {
  updateNativeReactionMode,
  updateNativeReactions,
  updateNativeReactionsEnabled,
  updateReactionPosition,
  updateReactions,
} from "../api/captions";
import type { ChannelDTO } from "../types.generated";
import { toast } from "./Toast";

/* Reações/Vote e reações nativas do Telegram, na aba Legendas
 * (divisor "OUTRAS OPÇÕES", Vote, nativas). Nomes, limites e
 * endpoints vêm dos cards antigos
 * (ReactionsCard/NativeReactionsCard) — nada inventado.
 * Vote é rascunho com Salvar; nativas salvam a cada toque,
 * otimistas via onChannelUpdated e revertendo se a API recusar,
 * pra overview e lista refletirem na hora. */

const VOTE_SLOTS = 5;
const NATIVE_EMOJI_SLOTS = ["👍", "❤️", "🔥", "😍", "🎉", "💯", "🤩", "👏", "⭐", "🥰"];

/** Mesma validação de emoji da dashboard antiga. */
function isEmoji(str: string): boolean {
  const emojiRegex =
    /^(\u00a9|\u00ae|[\u2000-\u3300]|\ud83c[\ud000-\udfff]|\ud83d[\ud000-\udfff]|\ud83e[\ud000-\udfff])+$/;
  return emojiRegex.test(str);
}

/** Primeiro emoji do texto colado/digitado, sem quebrar
 * sequências (ex.: ❤️, emojis com tom de pele). */
function firstEmoji(str: string): string {
  const Segmenter = (
    Intl as unknown as {
      Segmenter?: new (
        locales?: string,
        options?: { granularity: "grapheme" },
      ) => { segment: (input: string) => Iterable<{ segment: string }> };
    }
  ).Segmenter;
  if (Segmenter) {
    const segmenter = new Segmenter(undefined, { granularity: "grapheme" });
    for (const part of segmenter.segment(str)) return part.segment;
  }
  return Array.from(str)[0] ?? "";
}

function parseList(value: string | undefined): string[] {
  return (value ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

function slotsFrom(reactions: string | undefined): string[] {
  const list = parseList(reactions).slice(0, VOTE_SLOTS);
  return Array.from({ length: VOTE_SLOTS }, (_, i) => list[i] ?? "");
}

type NativeMode = "fixed" | "random";

export function ReactionsCards({
  channel,
  loading,
  onChannelUpdated,
  onVoteDirtyChange,
}: {
  channel: ChannelDTO;
  /** Detalhe do canal ainda carregando: edição bloqueada até chegar. */
  loading: boolean;
  onChannelUpdated: (channel: ChannelDTO) => void;
  /** Rascunho do Vote sem salvar, pro aviso ao sair do canal. */
  onVoteDirtyChange: (dirty: boolean) => void;
}) {
  return (
    <>
      <div className="flex items-center gap-3" aria-hidden>
        <span className="h-px flex-1 bg-[var(--border)]" />
        <span className="text-[10px] font-extrabold uppercase tracking-widest text-[var(--dim)]">
          Outras opções
        </span>
        <span className="h-px flex-1 bg-[var(--border)]" />
      </div>

      <VoteReactionsCard
        channel={channel}
        loading={loading}
        onChannelUpdated={onChannelUpdated}
        onDirtyChange={onVoteDirtyChange}
      />

      <NativeReactionsCard
        channel={channel}
        loading={loading}
        onChannelUpdated={onChannelUpdated}
      />
    </>
  );
}

function VoteReactionsCard({
  channel,
  loading,
  onChannelUpdated,
  onDirtyChange,
}: {
  channel: ChannelDTO;
  loading: boolean;
  onChannelUpdated: (channel: ChannelDTO) => void;
  onDirtyChange: (dirty: boolean) => void;
}) {
  const saved = channel.reactions ?? "";
  const [slots, setSlots] = useState<string[]>(() => slotsFrom(saved));
  const [saving, setSaving] = useState(false);

  // Detalhe do canal chegando depois atualiza os slots só se o
  // usuário ainda não mexeu neles (mesmo cuidado das legendas).
  const prevSavedRef = useRef(saved);
  useEffect(() => {
    const prevSaved = prevSavedRef.current;
    prevSavedRef.current = saved;
    setSlots((current) =>
      current.join(",") === slotsFrom(prevSaved).join(",") ? slotsFrom(saved) : current,
    );
  }, [saved]);

  const draft = slots.filter((s) => s.trim() !== "").join(",");
  const savedNormalized = parseList(saved).slice(0, VOTE_SLOTS).join(",");
  const dirty = draft !== savedNormalized;
  const filled = slots.filter(Boolean).length;

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange(false), [onDirtyChange]);

  const handleSlotChange = (index: number, value: string) => {
    const trimmed = value.trim();
    if (trimmed === "") {
      setSlots((current) => current.map((s, i) => (i === index ? "" : s)));
      return;
    }
    if (isEmoji(trimmed)) {
      const emoji = firstEmoji(trimmed);
      setSlots((current) => current.map((s, i) => (i === index ? emoji : s)));
    }
  };

  const clearSlot = (index: number) => {
    setSlots((current) => current.map((s, i) => (i === index ? "" : s)));
  };

  const save = async () => {
    if (saving || loading) return;
    setSaving(true);
    try {
      await updateReactions(channel.id, draft);

      // Como na antiga: se a linha das reações colide com uma
      // linha de botões, move as reações pra depois da última.
      let reactionPosition = channel.reactionPosition;
      const buttons = channel.buttons ?? [];
      if (draft.trim() !== "" && buttons.some((b) => b.positionY === reactionPosition)) {
        reactionPosition = buttons.reduce((max, b) => Math.max(max, b.positionY), -1) + 1;
        try {
          await updateReactionPosition(channel.id, reactionPosition);
        } catch (err) {
          // As reações já salvaram; só a posição ficou pra trás.
          onChannelUpdated({ ...channel, reactions: draft });
          toast.error(
            err instanceof Error ? err.message : "Reações salvas, mas a posição não ajustou.",
          );
          return;
        }
      }

      onChannelUpdated({ ...channel, reactions: draft, reactionPosition });
      toast.success("Reações atualizadas.");
    } catch (err) {
      // Rascunho fica nos slots pra tentar de novo.
      toast.error(err instanceof Error ? err.message : "Erro ao salvar as reações.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="rounded-[var(--radius)] bg-[var(--surface)] p-6 shadow-sm">
      <div className="flex items-center gap-4">
        <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
          <SmilePlus size={22} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate font-extrabold leading-snug text-[var(--text)]">
            Reações / Vote
          </span>
          <span className="mt-0.5 block text-sm font-semibold leading-snug text-[var(--dim)]">
            Até 5 emojis para votação rápida.
          </span>
        </span>
      </div>

      <div className="mt-4 flex flex-wrap items-center gap-2">
        <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--accent)]">
          {filled > 0 ? `${filled} de ${VOTE_SLOTS}` : "Desativadas"}
        </span>
        {dirty && (
          <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--dim)]">
            Alterações não salvas
          </span>
        )}
      </div>

      <div className="mt-6 grid grid-cols-5 gap-2.5">
        {slots.map((slot, index) => (
          <div
            key={index}
            className={`relative flex aspect-square min-h-12 items-center justify-center rounded-[18px] transition active:scale-[0.97] focus-within:ring-2 focus-within:ring-[var(--accent)] ${
              slot
                ? "bg-[var(--surface-soft)]"
                : "border-2 border-dashed border-[var(--border)]"
            } ${loading ? "opacity-50" : ""}`}
          >
            <input
              type="text"
              value={slot}
              disabled={loading || saving}
              onChange={(e) => handleSlotChange(index, e.target.value)}
              className="absolute inset-0 z-10 h-full w-full cursor-pointer text-center opacity-0 disabled:cursor-default"
              aria-label={`Slot de emoji ${index + 1}`}
              autoComplete="off"
            />
            {slot ? (
              <span aria-hidden className="pointer-events-none select-none text-2xl leading-none">
                {slot}
              </span>
            ) : (
              <Plus aria-hidden size={19} className="pointer-events-none text-[var(--dim)]" />
            )}
            {slot && (
              <button
                type="button"
                disabled={loading || saving}
                onClick={() => clearSlot(index)}
                aria-label={`Remover emoji do slot ${index + 1}`}
                className="absolute -right-1.5 -top-1.5 z-20 flex aspect-square size-7 min-h-7 min-w-7 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] p-0 leading-none text-[var(--on-accent)] shadow active:scale-90 disabled:opacity-50"
              >
                <X size={14} strokeWidth={2.5} className="shrink-0" />
              </button>
            )}
          </div>
        ))}
      </div>

      <button
        type="button"
        disabled={loading || saving || !dirty}
        onClick={() => void save()}
        className="mt-5 flex min-h-[56px] w-full items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-50"
      >
        <Check size={17} /> {saving ? "Salvando…" : "Salvar Reações"}
      </button>
    </div>
  );
}

function NativeReactionsCard({
  channel,
  loading,
  onChannelUpdated,
}: {
  channel: ChannelDTO;
  loading: boolean;
  onChannelUpdated: (channel: ChannelDTO) => void;
}) {
  const enabled = Boolean(channel.nativeReactionsEnabled);
  const mode: NativeMode = channel.nativeReactionMode === "random" ? "random" : "fixed";
  const selected = parseList(channel.nativeReactions);
  const [saving, setSaving] = useState<"toggle" | "mode" | "emoji" | null>(null);

  /** Salva otimista e reverte pro canal anterior se a API recusar. */
  async function save(
    kind: "toggle" | "mode" | "emoji",
    updated: ChannelDTO,
    request: () => Promise<void>,
    okMessage: string,
    errorMessage: string,
  ) {
    if (saving || loading) return;
    const previous = channel;
    setSaving(kind);
    onChannelUpdated(updated);
    try {
      await request();
      toast.success(okMessage);
    } catch (err) {
      onChannelUpdated(previous);
      toast.error(err instanceof Error ? err.message : errorMessage);
    } finally {
      setSaving(null);
    }
  }

  const toggleEnabled = () => {
    const next = !enabled;
    void save(
      "toggle",
      { ...channel, nativeReactionsEnabled: next },
      () => updateNativeReactionsEnabled(channel.id, next),
      next ? "Reações nativas ativadas." : "Reações nativas desativadas.",
      "Erro ao alternar as reações nativas.",
    );
  };

  const changeMode = (next: NativeMode) => {
    if (next === mode) return;
    void save(
      "mode",
      { ...channel, nativeReactionMode: next },
      () => updateNativeReactionMode(channel.id, next),
      next === "fixed" ? "Modo fixo ativado." : "Modo aleatório ativado.",
      "Erro ao alterar o modo das reações nativas.",
    );
  };

  const toggleEmoji = (emoji: string) => {
    const exists = selected.includes(emoji);
    const next = exists ? selected.filter((e) => e !== emoji) : [...selected, emoji];
    const nextValue = next.join(",");
    void save(
      "emoji",
      { ...channel, nativeReactions: nextValue },
      () => updateNativeReactions(channel.id, nextValue),
      exists ? "Emoji removido." : "Emoji adicionado.",
      "Erro ao salvar o emoji.",
    );
  };

  return (
    <div className="rounded-[var(--radius)] bg-[var(--surface)] p-6 shadow-sm">
      <div className="flex items-center gap-4">
        <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
          <Heart size={22} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate font-extrabold leading-snug text-[var(--text)]">
            Reações nativas
          </span>
          <span className="mt-0.5 block text-sm font-semibold leading-snug text-[var(--dim)]">
            Reações nativas do Telegram em vez do grid.
          </span>
        </span>
        <button
          type="button"
          role="switch"
          aria-checked={enabled}
          aria-label="Ativar reações nativas do Telegram"
          disabled={loading || saving === "toggle"}
          onClick={toggleEnabled}
          className="shrink-0 rounded-full p-1 disabled:opacity-50"
        >
          <span
            aria-hidden
            className={`relative block h-8 w-[52px] rounded-full transition-colors ${
              enabled ? "bg-[var(--accent)]" : "bg-[var(--border)]"
            }`}
          >
            <span
              className={`absolute top-1 h-6 w-6 rounded-full bg-white shadow transition-all ${
                enabled ? "left-[24px]" : "left-1"
              }`}
            />
          </span>
        </button>
      </div>

      <div className="mt-4 flex flex-wrap items-center gap-2">
        <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--accent)]">
          {enabled ? "Ativas" : "Desativadas"}
        </span>
        {enabled && (
          <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--dim)]">
            {mode === "fixed"
              ? `${selected.length} ${selected.length === 1 ? "emoji" : "emojis"}`
              : "Aleatório"}
          </span>
        )}
      </div>

      {enabled && (
        <div className="mt-6 flex flex-col gap-6">
          <div>
            <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">
              Modo
            </p>
            <div className="grid grid-cols-2 gap-3" role="group" aria-label="Modo das reações nativas">
              {(
                [
                  { id: "fixed", label: "Fixo", icon: Check },
                  { id: "random", label: "Aleatório", icon: Shuffle },
                ] as { id: NativeMode; label: string; icon: typeof Check }[]
              ).map((option) => (
                <button
                  key={option.id}
                  type="button"
                  aria-pressed={mode === option.id}
                  disabled={loading || saving === "mode"}
                  onClick={() => changeMode(option.id)}
                  className={`flex min-h-[52px] items-center justify-center gap-2 rounded-full px-4 font-extrabold leading-snug active:scale-[0.98] disabled:opacity-50 ${
                    mode === option.id
                      ? "bg-[var(--accent)] text-[var(--on-accent)]"
                      : "bg-[var(--surface-soft)] text-[var(--text)]"
                  }`}
                >
                  <option.icon size={16} /> {option.label}
                </button>
              ))}
            </div>
          </div>

          {mode === "fixed" ? (
            <div>
              <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">
                Escolha os emojis
              </p>
              <div className="grid grid-cols-5 gap-2.5">
                {NATIVE_EMOJI_SLOTS.map((emoji) => {
                  const isSelected = selected.includes(emoji);
                  return (
                    <button
                      key={emoji}
                      type="button"
                      aria-pressed={isSelected}
                      aria-label={`${isSelected ? "Remover" : "Adicionar"} reação ${emoji}`}
                      disabled={loading || saving === "emoji"}
                      onClick={() => toggleEmoji(emoji)}
                      className={`relative flex aspect-square min-h-12 items-center justify-center rounded-[18px] text-2xl leading-none transition active:scale-95 disabled:opacity-50 ${
                        isSelected
                          ? "bg-[var(--surface-soft)] ring-2 ring-[var(--accent)]"
                          : "bg-[var(--surface-soft)] opacity-60"
                      }`}
                    >
                      <span aria-hidden>{emoji}</span>
                      {isSelected && (
                        <span
                          aria-hidden
                          className="absolute -right-1.5 -top-1.5 flex h-6 w-6 items-center justify-center rounded-full bg-[var(--accent)] text-[var(--on-accent)] shadow"
                        >
                          <Check size={12} />
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
              {selected.length > 0 && (
                <p className="mt-4 rounded-[18px] bg-[var(--surface-soft)] px-5 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
                  O bot reagirá com:{" "}
                  <span className="text-base text-[var(--text)]">{selected.join(" ")}</span>
                </p>
              )}
            </div>
          ) : (
            <p className="flex items-start gap-3 rounded-[18px] bg-[var(--surface-soft)] px-5 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              <Shuffle size={16} className="mt-0.5 shrink-0 text-[var(--accent)]" />
              O bot escolherá um emoji aleatório da lista oficial do Telegram a cada postagem.
            </p>
          )}
        </div>
      )}
    </div>
  );
}
