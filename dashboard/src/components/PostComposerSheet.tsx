import { useEffect, useMemo, useRef, useState } from "react";
import {
  CalendarClock,
  Check,
  ChevronDown,
  Eye,
  FileText,
  Image as ImageIcon,
  Loader2,
  Paperclip,
  Plus,
  Send,
  Smile,
  Video,
  X,
} from "lucide-react";
import { fetchChannel } from "../api/channels";
import { publishPost } from "../api/post";
import type { ButtonDTO, ChannelDTO, PublishPostRequest } from "../types.generated";
import { BottomSheet } from "./BottomSheet";
import { CaptionPreview } from "./CaptionPreview";
import { ChannelAvatar } from "./Channels";
import { toast } from "./Toast";

/* Janela do "+" (Novo post), fluxo aprovado com o Gabriel:
 * escrever sem preview ao vivo -> Publicar abre "Confirmar envio"
 * com a representação fiel da postagem do Telegram (bolha, legenda
 * só o conteúdo, botões inline em linhas, reações como botões só de
 * emoji dividindo a largura) -> Confirmar envia pelo bot.
 * Opções do post: mídia por upload (um arquivo), botões extras só
 * desse post, reações/vote editáveis e o interruptor de legenda/
 * botões do canal. Fechar preserva o rascunho enquanto o app viver
 * (o componente fica montado, só a janela abre/fecha).
 * Agendar fica visível mas desligado: a API de agendamento atual
 * depende da sessão do PostBuilder e o executor perde grade/cores/
 * upload — ligar aqui criaria um fluxo quebrado. */

const MAX_EXTRA_BUTTONS = 20;
const VOTE_SLOTS = 5;
const MAX_PHOTO_BYTES = 10 << 20;
const MAX_MEDIA_BYTES = 50 << 20;
const QUICK_EMOJIS = ["😀", "😂", "❤️", "🔥", "👍", "🎉", "😍", "👏", "💯", "⭐", "🥰", "🤩"];

type ButtonStyle = "" | "primary" | "success" | "danger";

const STYLE_OPTIONS: { id: ButtonStyle; label: string; bg: string }[] = [
  { id: "", label: "Padrão", bg: "var(--surface-soft)" },
  { id: "primary", label: "Azul", bg: "#2481cc" },
  { id: "success", label: "Verde", bg: "#0ea573" },
  { id: "danger", label: "Vermelho", bg: "#e83e3e" },
];

interface ExtraButton {
  name: string;
  url: string;
  style: ButtonStyle;
}

function buttonColors(style: string | undefined): React.CSSProperties {
  switch (style) {
    case "primary":
      return { background: "#2481cc", color: "#fff" };
    case "success":
      return { background: "#0ea573", color: "#fff" };
    case "danger":
      return { background: "#e83e3e", color: "#fff" };
    default:
      return { background: "var(--surface-soft)", color: "var(--text)" };
  }
}

/** Mesmo tratamento de URL da aba Botões/dashboard antiga. */
function processUrl(url: string): string {
  const u = url.trim();
  const lower = u.toLowerCase();
  if (u.startsWith("@")) return `https://t.me/${u.slice(1).replace(/^\/+/, "")}`;
  if (lower.startsWith("t.me/")) return `https://t.me/${u.slice(5).replace(/^\/+/, "")}`;
  if (lower.startsWith("telegram.me/"))
    return `https://t.me/${u.slice("telegram.me/".length).replace(/^\/+/, "")}`;
  if (!u.includes("://") && u.includes(".")) return `https://${u}`;
  return u;
}

function validUrl(url: string): boolean {
  const u = processUrl(url);
  if (!u) return false;
  try {
    const parsed = new URL(u);
    if (parsed.protocol === "tg:") return true;
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return false;
    if (!parsed.hostname) return false;
    if (
      (parsed.hostname === "t.me" || parsed.hostname === "telegram.me") &&
      !parsed.pathname.replace(/\//g, "")
    ) {
      return false;
    }
    return true;
  } catch {
    return false;
  }
}

/** Mesma validação de emoji do card Reações/Vote. */
function isEmoji(str: string): boolean {
  const emojiRegex =
    /^(\u00a9|\u00ae|[\u2000-\u3300]|\ud83c[\ud000-\udfff]|\ud83d[\ud000-\udfff]|\ud83e[\ud000-\udfff])+$/;
  return emojiRegex.test(str);
}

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

function slotsFrom(reactions: string | undefined): string[] {
  const list = (reactions ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
    .slice(0, VOTE_SLOTS);
  return Array.from({ length: VOTE_SLOTS }, (_, i) => list[i] ?? "");
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1).replace(".", ",")} MB`;
}

interface Props {
  open: boolean;
  authenticated: boolean;
  channels: ChannelDTO[];
  /** Canal aberto na dashboard; o seletor começa nele. */
  selectedChannelId: number | null;
  onClose: () => void;
}

export function PostComposerSheet({
  open,
  authenticated,
  channels,
  selectedChannelId,
  onClose,
}: Props) {
  const [step, setStep] = useState<"compose" | "confirm">("compose");
  const [channelId, setChannelId] = useState<number | null>(null);
  const [details, setDetails] = useState<Record<number, ChannelDTO>>({});
  const [detailLoading, setDetailLoading] = useState(false);
  const [channelMenuOpen, setChannelMenuOpen] = useState(false);

  // Rascunho: vive no componente montado, fechar não perde nada.
  const [text, setText] = useState("");
  const [media, setMedia] = useState<File | null>(null);
  const [mediaUrl, setMediaUrl] = useState("");
  const [extras, setExtras] = useState<ExtraButton[]>([]);
  const [extraFormOpen, setExtraFormOpen] = useState(false);
  const [extraName, setExtraName] = useState("");
  const [extraUrl, setExtraUrl] = useState("");
  const [extraStyle, setExtraStyle] = useState<ButtonStyle>("");
  const [reactionsEnabled, setReactionsEnabled] = useState(true);
  const [reactionSlots, setReactionSlots] = useState<string[]>(() => slotsFrom(undefined));
  const reactionsTouched = useRef(false);
  const [useChannel, setUseChannel] = useState(true);
  const [emojiOpen, setEmojiOpen] = useState(false);
  const [publishing, setPublishing] = useState(false);

  const photoInput = useRef<HTMLInputElement>(null);
  const videoInput = useRef<HTMLInputElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const textRef = useRef<HTMLTextAreaElement>(null);

  // Abrir volta pro passo de escrever; o canal começa no aberto
  // (ou no primeiro da lista) se ainda não houver escolha no rascunho.
  useEffect(() => {
    if (!open) return;
    setStep("compose");
    setChannelMenuOpen(false);
    setChannelId((current) => {
      if (current && channels.some((c) => c.id === current)) return current;
      if (selectedChannelId && channels.some((c) => c.id === selectedChannelId)) {
        return selectedChannelId;
      }
      return channels[0]?.id ?? null;
    });
  }, [open, channels, selectedChannelId]);

  const channel: ChannelDTO | null = useMemo(() => {
    if (!channelId) return null;
    return details[channelId] ?? channels.find((c) => c.id === channelId) ?? null;
  }, [channelId, channels, details]);

  // Detalhe do canal escolhido (legenda, botões e reações reais pra
  // confirmação fiel). Cache por canal enquanto o app viver.
  useEffect(() => {
    if (!open || !channelId || details[channelId]) return;
    let cancelled = false;
    setDetailLoading(true);
    fetchChannel(channelId)
      .then((detail) => {
        if (cancelled) return;
        setDetails((prev) => ({ ...prev, [channelId]: detail.channel }));
      })
      .catch((err) => {
        if (!cancelled) {
          toast.error(err instanceof Error ? err.message : "Erro ao carregar o canal");
        }
      })
      .finally(() => {
        if (!cancelled) setDetailLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, channelId, details]);

  // Reações começam pelas do canal; se o usuário já editou, ficam as dele.
  useEffect(() => {
    if (!channel || reactionsTouched.current) return;
    setReactionSlots(slotsFrom(channel.reactions));
    setReactionsEnabled(Boolean(channel.reactions?.trim()));
  }, [channel]);

  useEffect(() => {
    if (!media) {
      setMediaUrl("");
      return;
    }
    const url = URL.createObjectURL(media);
    setMediaUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [media]);

  if (!open) return null;

  const reactions = reactionSlots.filter(Boolean);
  const caption = useChannel ? (channel?.defaultCaption?.caption ?? "") : "";
  const channelButtons: ButtonDTO[] = useChannel ? (channel?.buttons ?? []) : [];

  const pickMedia = (file: File | undefined) => {
    if (!file) return;
    const isPhoto = file.type.startsWith("image/") && file.type !== "image/gif";
    const limit = isPhoto ? MAX_PHOTO_BYTES : MAX_MEDIA_BYTES;
    if (file.size > limit) {
      toast.error(
        `Arquivo muito grande: máximo de ${limit >> 20} MB para ${isPhoto ? "foto" : "vídeo/arquivo"}.`,
      );
      return;
    }
    setMedia(file);
  };

  const addExtra = () => {
    const name = extraName.trim();
    if (!name) {
      toast.error("Dê um nome ao botão extra.");
      return;
    }
    if (!validUrl(extraUrl)) {
      toast.error("URL do botão extra inválida.");
      return;
    }
    if (extras.length >= MAX_EXTRA_BUTTONS) {
      toast.error(`Máximo de ${MAX_EXTRA_BUTTONS} botões extras por post.`);
      return;
    }
    setExtras((prev) => [...prev, { name, url: processUrl(extraUrl), style: extraStyle }]);
    setExtraName("");
    setExtraUrl("");
    setExtraStyle("");
    setExtraFormOpen(false);
  };

  const goConfirm = () => {
    if (!channel) {
      toast.error("Selecione um canal para publicar.");
      return;
    }
    if (!text.trim() && !media) {
      toast.error("Escreva um texto ou anexe uma mídia para publicar.");
      return;
    }
    setStep("confirm");
  };

  const publish = async () => {
    if (!channel || publishing) return;
    const payload: PublishPostRequest = {
      text: text.trim(),
      useChannelCaptionButtons: useChannel,
      extraButtons: extras.map((b) => ({
        nameButton: b.name,
        buttonUrl: b.url,
        style: b.style || undefined,
      })),
      reactionsEnabled,
      reactions: reactionsEnabled ? reactions : [],
    };
    setPublishing(true);
    try {
      await publishPost(channel.id, payload, media);
      toast.success(`Post publicado no canal ${channel.title || ""}.`.trim());
      // Limpa o post enviado; canal e interruptores ficam pro próximo.
      setText("");
      setMedia(null);
      setExtras([]);
      reactionsTouched.current = false;
      onClose();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao publicar o post.");
    } finally {
      setPublishing(false);
    }
  };

  const mediaKind = !media
    ? null
    : media.type.startsWith("image/") && media.type !== "image/gif"
      ? "photo"
      : media.type.startsWith("video/")
        ? "video"
        : "document";

  return (
    <BottomSheet
      ariaLabel={step === "compose" ? "Novo post" : "Confirmar envio"}
      title={step === "compose" ? "Novo post" : "Confirmar envio"}
      subtitle={
        step === "confirm" && channel
          ? `Enviar para o canal ${channel.title || "sem nome"}?`
          : undefined
      }
      onClose={onClose}
      footer={
        step === "compose" ? (
          <div className="grid grid-cols-[1fr_1.4fr] gap-2.5">
            <button
              type="button"
              aria-disabled="true"
              onClick={() =>
                toast.info(
                  "Agendar pela janela do + ainda não está ligado: a API de agendamento depende da sessão do PostBuilder.",
                )
              }
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--dim)] opacity-70"
            >
              <CalendarClock size={19} />
              Agendar
            </button>
            <button
              type="button"
              onClick={goConfirm}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99]"
            >
              <Send size={19} />
              Publicar
            </button>
          </div>
        ) : (
          <div className="grid grid-cols-[1fr_1.6fr] gap-2.5">
            <button
              type="button"
              disabled={publishing}
              onClick={() => setStep("compose")}
              className="flex min-h-[56px] items-center justify-center rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
            >
              Voltar
            </button>
            <button
              type="button"
              disabled={publishing}
              onClick={() => void publish()}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-60"
            >
              {publishing ? <Loader2 size={19} className="animate-spin" /> : <Send size={19} />}
              {publishing ? "Enviando…" : "Confirmar e enviar"}
            </button>
          </div>
        )
      }
    >
      {!authenticated ? (
        <p className="rounded-[18px] bg-[var(--surface-soft)] px-5 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          Abra a dashboard pelo Telegram para publicar nos seus canais.
        </p>
      ) : channels.length === 0 ? (
        <p className="rounded-[18px] bg-[var(--surface-soft)] px-5 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          Nenhum canal conectado ainda. Adicione o bot como administrador de um canal para
          publicar por aqui.
        </p>
      ) : step === "compose" ? (
        <div className="flex flex-col gap-5">
          {/* Seletor de canal */}
          <div className="relative">
            <button
              type="button"
              aria-haspopup="listbox"
              aria-expanded={channelMenuOpen}
              onClick={() => setChannelMenuOpen((v) => !v)}
              className="flex min-h-[56px] w-full items-center gap-3 rounded-full bg-[var(--surface-soft)] py-2 pl-2 pr-4 text-left"
            >
              {channel && <ChannelAvatar channel={channel} size={40} />}
              <span className="min-w-0 flex-1 truncate font-extrabold text-[var(--text)]">
                {channel?.title || "Selecione o canal"}
              </span>
              {detailLoading && <Loader2 size={18} className="shrink-0 animate-spin text-[var(--dim)]" />}
              <ChevronDown size={20} className="shrink-0 text-[var(--dim)]" />
            </button>
            {channelMenuOpen && (
              <div
                role="listbox"
                aria-label="Canais"
                className="absolute inset-x-0 top-full z-20 mt-2 max-h-64 overflow-y-auto rounded-[20px] bg-[var(--surface)] p-2 shadow-2xl ring-1 ring-[var(--border)]"
              >
                {channels.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    role="option"
                    aria-selected={c.id === channelId}
                    onClick={() => {
                      setChannelId(c.id);
                      setChannelMenuOpen(false);
                      reactionsTouched.current = false;
                    }}
                    className="flex w-full items-center gap-3 rounded-[14px] px-2 py-2 text-left active:bg-[var(--surface-soft)]"
                  >
                    <ChannelAvatar channel={c} size={36} />
                    <span className="min-w-0 flex-1 truncate font-extrabold text-[var(--text)]">
                      {c.title || "Canal sem nome"}
                    </span>
                    {c.id === channelId && <Check size={19} className="shrink-0 text-[var(--accent)]" />}
                  </button>
                ))}
              </div>
            )}
          </div>

          {/* Texto do post */}
          <textarea
            ref={textRef}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="Escreva seu post..."
            rows={5}
            className="w-full resize-none rounded-[20px] bg-[var(--surface-soft)] px-5 py-4 text-base font-semibold leading-relaxed text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
          />

          {/* Mídia anexada */}
          {media && (
            <div className="flex items-center gap-3 rounded-[18px] bg-[var(--surface-soft)] p-3">
              {mediaKind === "photo" && mediaUrl ? (
                <img src={mediaUrl} alt="" className="h-14 w-14 shrink-0 rounded-[12px] object-cover" />
              ) : mediaKind === "video" && mediaUrl ? (
                <video src={mediaUrl} className="h-14 w-14 shrink-0 rounded-[12px] object-cover" muted />
              ) : (
                <span className="flex h-14 w-14 shrink-0 items-center justify-center rounded-[12px] bg-[var(--surface)] text-[var(--accent)]">
                  <FileText size={24} />
                </span>
              )}
              <span className="min-w-0 flex-1">
                <span className="block truncate font-extrabold text-[var(--text)]">{media.name}</span>
                <span className="block text-sm font-semibold text-[var(--dim)]">
                  {formatBytes(media.size)}
                </span>
              </span>
              <button
                type="button"
                aria-label="Remover mídia"
                onClick={() => setMedia(null)}
                className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[var(--surface)] text-[var(--text)] active:scale-95"
              >
                <X size={18} />
              </button>
            </div>
          )}

          {/* Ações: foto, vídeo, arquivo, emoji */}
          <div className="flex items-center gap-3">
            <MediaButton label="Adicionar foto" onClick={() => photoInput.current?.click()}>
              <ImageIcon size={22} />
            </MediaButton>
            <MediaButton label="Adicionar vídeo" onClick={() => videoInput.current?.click()}>
              <Video size={22} />
            </MediaButton>
            <MediaButton label="Adicionar arquivo" onClick={() => fileInput.current?.click()}>
              <Paperclip size={22} />
            </MediaButton>
            <MediaButton
              label="Adicionar emoji"
              active={emojiOpen}
              onClick={() => setEmojiOpen((v) => !v)}
            >
              <Smile size={22} />
            </MediaButton>
            <input
              ref={photoInput}
              type="file"
              accept="image/*"
              className="hidden"
              onChange={(e) => {
                pickMedia(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
            <input
              ref={videoInput}
              type="file"
              accept="video/*"
              className="hidden"
              onChange={(e) => {
                pickMedia(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
            <input
              ref={fileInput}
              type="file"
              className="hidden"
              onChange={(e) => {
                pickMedia(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </div>
          {emojiOpen && (
            <div className="flex flex-wrap gap-1.5" aria-label="Emojis rápidos">
              {QUICK_EMOJIS.map((emoji) => (
                <button
                  key={emoji}
                  type="button"
                  aria-label={`Inserir ${emoji}`}
                  onClick={() => {
                    setText((prev) => prev + emoji);
                    textRef.current?.focus();
                  }}
                  className="flex size-11 items-center justify-center rounded-full bg-[var(--surface-soft)] text-xl active:scale-95"
                >
                  {emoji}
                </button>
              ))}
            </div>
          )}

          {/* Botões extras só desse post */}
          <section aria-label="Botões extras" className="flex flex-col gap-3">
            <h4 className="font-black text-[var(--text)]">Botões extras</h4>
            {extras.length > 0 && (
              <div className="flex flex-wrap gap-2">
                {extras.map((extra, i) => (
                  <span
                    key={`${extra.name}-${i}`}
                    className="flex items-center gap-2 rounded-full py-2 pl-4 pr-2 text-sm font-extrabold"
                    style={buttonColors(extra.style)}
                  >
                    <span className="max-w-40 truncate">{extra.name}</span>
                    <button
                      type="button"
                      aria-label={`Remover botão extra ${extra.name}`}
                      onClick={() => setExtras((prev) => prev.filter((_, j) => j !== i))}
                      className="flex size-6 shrink-0 items-center justify-center rounded-full bg-black/15 active:scale-90"
                    >
                      <X size={13} strokeWidth={2.5} />
                    </button>
                  </span>
                ))}
              </div>
            )}
            {extraFormOpen ? (
              <div className="flex flex-col gap-2.5 rounded-[18px] bg-[var(--surface-soft)] p-4">
                <input
                  type="text"
                  value={extraName}
                  onChange={(e) => setExtraName(e.target.value)}
                  placeholder="Nome do botão"
                  maxLength={64}
                  className="min-h-[50px] w-full rounded-[14px] bg-[var(--surface)] px-4 font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
                />
                <input
                  type="url"
                  inputMode="url"
                  value={extraUrl}
                  onChange={(e) => setExtraUrl(e.target.value)}
                  placeholder="URL (https://... ou @canal)"
                  className="min-h-[50px] w-full rounded-[14px] bg-[var(--surface)] px-4 font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
                />
                <div className="flex flex-wrap items-center gap-2" role="radiogroup" aria-label="Cor do botão extra">
                  {STYLE_OPTIONS.map((option) => (
                    <button
                      key={option.id || "padrao"}
                      type="button"
                      role="radio"
                      aria-checked={extraStyle === option.id}
                      onClick={() => setExtraStyle(option.id)}
                      className={`flex min-h-[42px] items-center gap-2 rounded-full px-4 text-sm font-extrabold text-[var(--text)] ${
                        extraStyle === option.id
                          ? "ring-2 ring-[var(--accent)]"
                          : "ring-1 ring-[var(--border)]"
                      }`}
                    >
                      <span
                        aria-hidden
                        className="size-4 shrink-0 rounded-full ring-1 ring-black/10"
                        style={{ background: option.bg }}
                      />
                      {option.label}
                    </button>
                  ))}
                </div>
                <div className="grid grid-cols-2 gap-2.5">
                  <button
                    type="button"
                    onClick={() => setExtraFormOpen(false)}
                    className="min-h-[50px] rounded-full bg-[var(--surface)] font-extrabold text-[var(--text)]"
                  >
                    Cancelar
                  </button>
                  <button
                    type="button"
                    onClick={addExtra}
                    className="min-h-[50px] rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)]"
                  >
                    Adicionar
                  </button>
                </div>
              </div>
            ) : (
              <button
                type="button"
                onClick={() => setExtraFormOpen(true)}
                className="flex min-h-[50px] items-center justify-center gap-2 rounded-full border-2 border-dashed border-[var(--border)] font-extrabold text-[var(--dim)] active:scale-[0.99]"
              >
                <Plus size={18} />
                Adicionar botão
              </button>
            )}
          </section>

          {/* Reações / Vote desse post */}
          <section aria-label="Reações / Vote" className="flex flex-col gap-3">
            <div className="flex items-center gap-4">
              <h4 className="min-w-0 flex-1 font-black text-[var(--text)]">Reações / Vote</h4>
              <Switch
                label="Ativar reações neste post"
                checked={reactionsEnabled}
                onChange={(checked) => {
                  reactionsTouched.current = true;
                  setReactionsEnabled(checked);
                }}
              />
            </div>
            {reactionsEnabled && (
              <div className="grid grid-cols-5 gap-2.5">
                {reactionSlots.map((slot, index) => (
                  <div
                    key={index}
                    className={`relative flex aspect-square min-h-12 items-center justify-center rounded-[18px] transition active:scale-[0.97] focus-within:ring-2 focus-within:ring-[var(--accent)] ${
                      slot ? "bg-[var(--surface-soft)]" : "border-2 border-dashed border-[var(--border)]"
                    }`}
                  >
                    <input
                      type="text"
                      value={slot}
                      onChange={(e) => {
                        const trimmed = e.target.value.trim();
                        reactionsTouched.current = true;
                        setReactionSlots((current) =>
                          current.map((s, i) => {
                            if (i !== index) return s;
                            if (trimmed === "") return "";
                            return isEmoji(trimmed) ? firstEmoji(trimmed) : s;
                          }),
                        );
                      }}
                      className="absolute inset-0 z-10 h-full w-full cursor-pointer text-center opacity-0"
                      aria-label={`Reação ${index + 1}`}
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
                        aria-label={`Remover reação ${index + 1}`}
                        onClick={() => {
                          reactionsTouched.current = true;
                          setReactionSlots((current) =>
                            current.map((s, i) => (i === index ? "" : s)),
                          );
                        }}
                        className="absolute -right-1.5 -top-1.5 z-20 flex aspect-square size-7 min-h-7 min-w-7 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] p-0 leading-none text-[var(--on-accent)] shadow active:scale-90"
                      >
                        <X size={14} strokeWidth={2.5} className="shrink-0" />
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Legenda e botões do canal */}
          <div className="flex items-center gap-4 rounded-[18px] bg-[var(--surface-soft)] px-5 py-4">
            <span className="min-w-0 flex-1 font-extrabold leading-snug text-[var(--text)]">
              Usar legenda e botões do canal
            </span>
            <Switch label="Usar legenda e botões do canal" checked={useChannel} onChange={setUseChannel} />
          </div>
        </div>
      ) : (
        channel && (
          <TelegramPostPreview
            channel={channel}
            text={text.trim()}
            caption={caption}
            media={media}
            mediaUrl={mediaUrl}
            mediaKind={mediaKind}
            channelButtons={channelButtons}
            extras={extras}
            reactions={reactionsEnabled ? reactions : []}
          />
        )
      )}
    </BottomSheet>
  );
}

function MediaButton({
  label,
  active,
  onClick,
  children,
}: {
  label: string;
  active?: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={active}
      onClick={onClick}
      className={`flex size-14 shrink-0 items-center justify-center rounded-full active:scale-95 ${
        active
          ? "bg-[var(--accent)] text-[var(--on-accent)]"
          : "bg-[var(--surface-soft)] text-[var(--text)]"
      }`}
    >
      {children}
    </button>
  );
}

function Switch({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      onClick={() => onChange(!checked)}
      className={`relative h-8 w-[52px] shrink-0 rounded-full transition-colors ${
        checked ? "bg-[var(--accent)]" : "bg-[var(--border)]"
      }`}
    >
      <span
        aria-hidden
        className={`absolute top-1 h-6 w-6 rounded-full bg-white shadow transition-all ${
          checked ? "left-[24px]" : "left-1"
        }`}
      />
    </button>
  );
}

/* Representação fiel da postagem do canal no Telegram: bolha com o
 * nome do canal, mídia, texto e só o conteúdo da legenda embaixo,
 * visualizações/horário no canto; botões inline colados em linhas
 * ocupando a largura e reações como botões só de emoji dividindo a
 * largura conforme a quantidade. */
function TelegramPostPreview({
  channel,
  text,
  caption,
  media,
  mediaUrl,
  mediaKind,
  channelButtons,
  extras,
  reactions,
}: {
  channel: ChannelDTO;
  text: string;
  caption: string;
  media: File | null;
  mediaUrl: string;
  mediaKind: "photo" | "video" | "document" | null;
  channelButtons: ButtonDTO[];
  extras: ExtraButton[];
  reactions: string[];
}) {
  const rows = useMemo(() => {
    const byRow = new Map<number, ButtonDTO[]>();
    for (const button of channelButtons) {
      const row = byRow.get(button.positionY) ?? [];
      row.push(button);
      byRow.set(button.positionY, row);
    }
    return [...byRow.entries()]
      .sort(([a], [b]) => a - b)
      .map(([, row]) => [...row].sort((a, b) => a.positionX - b.positionX));
  }, [channelButtons]);

  const time = new Date().toLocaleTimeString("pt-BR", {
    hour: "2-digit",
    minute: "2-digit",
  });

  return (
    <div aria-label="Como o post fica no Telegram" className="flex flex-col gap-1.5">
      <div className="rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5">
        <p className="truncate font-extrabold leading-snug text-[var(--accent)]">
          {channel.title || "Canal sem nome"}
        </p>
        {media && mediaKind === "photo" && mediaUrl && (
          <img
            src={mediaUrl}
            alt=""
            className="mt-2.5 max-h-72 w-full rounded-[12px] object-cover"
          />
        )}
        {media && mediaKind === "video" && mediaUrl && (
          <video src={mediaUrl} controls className="mt-2.5 max-h-72 w-full rounded-[12px]" />
        )}
        {media && mediaKind === "document" && (
          <div className="mt-2.5 flex items-center gap-3 rounded-[12px] bg-[var(--surface)] p-3">
            <span className="flex size-11 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-[var(--on-accent)]">
              <FileText size={20} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-extrabold text-[var(--text)]">{media.name}</span>
              <span className="block text-sm font-semibold text-[var(--dim)]">
                {formatBytes(media.size)}
              </span>
            </span>
          </div>
        )}
        {text && (
          <p className="mt-1.5 whitespace-pre-wrap break-words font-semibold leading-relaxed text-[var(--text)]">
            {text}
          </p>
        )}
        {caption.trim() && (
          <div
            className={`whitespace-pre-wrap break-words font-semibold leading-relaxed text-[var(--text)] ${
              text || media ? "mt-3" : "mt-1.5"
            }`}
          >
            <CaptionPreview text={caption} emptyText="" />
          </div>
        )}
        <p className="mt-2 flex items-center justify-end gap-1.5 text-xs font-semibold text-[var(--dim)]">
          <Eye size={14} aria-hidden />
          <span>0</span>
          <span>{time}</span>
        </p>
      </div>

      {rows.map((row, i) => (
        <div key={`canal-${i}`} className="flex gap-1.5">
          {row.map((button) => (
            <span
              key={button.buttonId}
              className="flex min-h-[48px] min-w-0 flex-1 items-center justify-center truncate rounded-[12px] px-3 text-center font-extrabold"
              style={buttonColors(button.style)}
            >
              <span className="truncate">{button.nameButton}</span>
            </span>
          ))}
        </div>
      ))}
      {extras.map((extra, i) => (
        <span
          key={`extra-${i}`}
          className="flex min-h-[48px] items-center justify-center truncate rounded-[12px] px-3 text-center font-extrabold"
          style={buttonColors(extra.style)}
        >
          <span className="truncate">{extra.name}</span>
        </span>
      ))}
      {reactions.length > 0 && (
        <div className="flex gap-1.5" aria-label="Reações do post">
          {reactions.map((emoji, i) => (
            <span
              key={`${emoji}-${i}`}
              className="flex min-h-[48px] min-w-0 flex-1 items-center justify-center rounded-[12px] bg-[var(--surface-soft)] text-[22px] leading-none"
            >
              {emoji}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
