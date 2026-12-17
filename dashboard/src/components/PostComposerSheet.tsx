import { useEffect, useMemo, useRef, useState } from "react";
import {
  CalendarClock,
  Check,
  ChevronDown,
  Code2,
  Copy,
  FileText,
  Image as ImageIcon,
  Loader2,
  Paperclip,
  Plus,
  Send,
  Smile,
  Trash2,
  Video,
  X,
} from "lucide-react";
import { fetchChannel } from "../api/channels";
import {
  createPostBuilderCode,
  publishPost,
  schedulePost,
  type PostPayload,
} from "../api/post";
import type { ButtonDTO, ChannelDTO } from "../types.generated";
import {
  destinationState,
  displayDestination,
  normalizeDestination,
} from "../lib/buttonDestination";
import {
  WEEKDAY_SHORT,
  addDays,
  formatScheduleChoice,
  parseDateTime,
  toDateInputValue,
  toTimeInputValue,
  type ScheduleChoice,
} from "../lib/scheduleFormat";
import { BottomSheet } from "./BottomSheet";
import { ChannelAvatar } from "./Channels";
import { DestinationInput } from "./DestinationInput";
import { RichTextEditor } from "./RichTextEditor";
import { TelegramPreview, type PreviewButton } from "./TelegramPreview";
import { toast } from "./Toast";

/* Janela do "+" (Novo post), fluxo validado com o Gabriel no mock:
 * escrever sem preview ao vivo (RichTextEditor igual ao das
 * legendas) -> Publicar abre a confirmação como tela do Telegram
 * -> Confirmar envia pelo bot. Agendar abre o painel de horário e
 * confirma na mesma tela do Telegram. O código PostBuilder é ação
 * discreta no preview e na tela de sucesso (nunca no rodapé de
 * escrever); some ao sair do preview/fechar e só volta pelo botão.
 * Botões extras vivem em linhas de 1 a 3 (arrastar junta/separa,
 * toque curto edita). Fechar preserva o rascunho enquanto o app
 * viver (o componente fica montado, só a janela abre/fecha). */

const MAX_EXTRA_BUTTONS = 20;
const MAX_PER_ROW = 3;
const VOTE_SLOTS = 5;
const MAX_PHOTO_BYTES = 10 << 20;
const MAX_MEDIA_BYTES = 50 << 20;
const QUICK_EMOJIS = ["😀", "😂", "❤️", "🔥", "👍", "🎉", "😍", "👏", "💯", "⭐", "🥰", "🤩"];

type ButtonStyle = "" | "primary" | "success" | "danger";
type Step = "compose" | "confirm" | "schedule" | "scheduleConfirm" | "success";

const STYLE_OPTIONS: { id: ButtonStyle; label: string; bg: string }[] = [
  { id: "", label: "Padrão", bg: "var(--surface-soft)" },
  { id: "primary", label: "Azul", bg: "#2481cc" },
  { id: "success", label: "Verde", bg: "#0ea573" },
  { id: "danger", label: "Vermelho", bg: "#e83e3e" },
];

interface ExtraButton {
  id: string;
  name: string;
  url: string;
  style: ButtonStyle;
  row: number;
}

/** Cor do extra indicada por uma bolinha discreta na linha
 * surface-soft (a linha inteira não é pintada). */
function styleDotColor(style: string | undefined): string | null {
  switch (style) {
    case "primary":
      return "#2481cc";
    case "success":
      return "#0ea573";
    case "danger":
      return "#e83e3e";
    default:
      return null;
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

/** Agrupa extras por linha preservando a ordem dentro da linha. */
function groupExtras(extras: ExtraButton[]): ExtraButton[][] {
  const rows = new Map<number, ExtraButton[]>();
  for (const extra of extras) {
    const row = rows.get(extra.row) ?? [];
    row.push(extra);
    rows.set(extra.row, row);
  }
  return [...rows.entries()].sort(([a], [b]) => a - b).map(([, row]) => row);
}

/** Achata as linhas de volta, renumerando row 0-based sem buracos. */
function flattenRows(rows: ExtraButton[][]): ExtraButton[] {
  return rows.flatMap((row, rowIndex) => row.map((extra) => ({ ...extra, row: rowIndex })));
}

function defaultScheduleChoice(): ScheduleChoice {
  const tomorrow = addDays(new Date(), 1);
  return {
    type: "once",
    date: toDateInputValue(tomorrow),
    time: "09:00",
    weekday: tomorrow.getDay(),
  };
}

interface PostSnapshot {
  channelId: number;
  payload: PostPayload;
  media: File | null;
  fingerprint: string;
}

interface SuccessInfo {
  kind: "published" | "scheduled";
  channelTitle: string;
  summary?: string;
  code: string | null;
  snapshot: PostSnapshot;
}

interface Props {
  open: boolean;
  authenticated: boolean;
  channels: ChannelDTO[];
  /** Canal aberto na dashboard; o seletor começa nele. */
  selectedChannelId: number | null;
  onClose: () => void;
  /** Depois de agendar: overview/lista recarregam os agendamentos. */
  onSchedulesChanged?: () => void;
}

export function PostComposerSheet({
  open,
  authenticated,
  channels,
  selectedChannelId,
  onClose,
  onSchedulesChanged,
}: Props) {
  const [step, setStep] = useState<Step>("compose");
  const [channelId, setChannelId] = useState<number | null>(null);
  const [details, setDetails] = useState<Record<number, ChannelDTO>>({});
  const [detailLoading, setDetailLoading] = useState(false);
  const [channelMenuOpen, setChannelMenuOpen] = useState(false);

  // Rascunho: vive no componente montado, fechar não perde nada.
  const [text, setText] = useState("");
  const [media, setMedia] = useState<File | null>(null);
  const [mediaUrl, setMediaUrl] = useState("");
  const [extras, setExtras] = useState<ExtraButton[]>([]);
  const [reactionsEnabled, setReactionsEnabled] = useState(true);
  const [reactionSlots, setReactionSlots] = useState<string[]>(() => slotsFrom(undefined));
  const reactionsTouched = useRef(false);
  const [useChannel, setUseChannel] = useState(true);
  const [emojiOpen, setEmojiOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [scheduleChoice, setScheduleChoice] = useState<ScheduleChoice>(defaultScheduleChoice);
  // Remonta editor/extras ao limpar o rascunho (histórico/form zerados).
  const [draftKey, setDraftKey] = useState(0);

  // Código PostBuilder: escondido por padrão, só aparece pelo botão
  // no preview/sucesso; conteúdo igual reusa, alterado gera novo.
  const [pbCode, setPbCode] = useState<{ code: string; fingerprint: string } | null>(null);
  const [pbVisible, setPbVisible] = useState(false);
  const [pbLoading, setPbLoading] = useState(false);
  const [successInfo, setSuccessInfo] = useState<SuccessInfo | null>(null);

  const photoInput = useRef<HTMLInputElement>(null);
  const videoInput = useRef<HTMLInputElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const insertTextRef = useRef<((text: string) => void) | null>(null);
  const wasOpen = useRef(false);

  // Abrir volta pro passo de escrever (código escondido); o canal
  // começa no aberto (ou no primeiro) se o rascunho não tiver escolha.
  useEffect(() => {
    if (open && !wasOpen.current) {
      setStep("compose");
      setChannelMenuOpen(false);
      setPbVisible(false);
      setSuccessInfo(null);
      // Detalhe fresco a cada abertura: legenda/botões/reações do
      // preview refletem edições feitas nas abas.
      setDetails({});
      setChannelId((current) => {
        if (current && channels.some((c) => c.id === current)) return current;
        if (selectedChannelId && channels.some((c) => c.id === selectedChannelId)) {
          return selectedChannelId;
        }
        return channels[0]?.id ?? null;
      });
    }
    wasOpen.current = open;
  }, [open, channels, selectedChannelId]);

  const channel: ChannelDTO | null = useMemo(() => {
    if (!channelId) return null;
    return details[channelId] ?? channels.find((c) => c.id === channelId) ?? null;
  }, [channelId, channels, details]);

  // Detalhe do canal escolhido (legenda, botões e reações reais pra
  // confirmação fiel). Cache por canal enquanto o app viver.
  useEffect(() => {
    if (!open || !channelId || details[channelId]) return;
    const controller = new AbortController();
    setDetailLoading(true);
    fetchChannel(channelId, controller.signal)
      .then((detail) => {
        setDetails((prev) => ({ ...prev, [channelId]: detail.channel }));
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          toast.error(err instanceof Error ? err.message : "Erro ao carregar o canal");
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setDetailLoading(false);
      });
    return () => controller.abort();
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

  // Linhas do preview: grade do canal (positionY/X) e depois
  // extras; a tira de reações entra na posição salva do canal
  // entre as linhas dele (extras depois), igual ao envio.
  const { previewRows, previewReactionsAfterRow } = useMemo(() => {
    const channelButtons: ButtonDTO[] = useChannel ? (channel?.buttons ?? []) : [];
    const byRow = new Map<number, ButtonDTO[]>();
    for (const button of channelButtons) {
      const row = byRow.get(button.positionY) ?? [];
      row.push(button);
      byRow.set(button.positionY, row);
    }
    const channelRows = [...byRow.entries()]
      .sort(([a], [b]) => a - b)
      .map(([, row]) =>
        [...row]
          .sort((a, b) => a.positionX - b.positionX)
          .map((b) => ({ name: b.nameButton, url: b.buttonUrl, style: b.style })),
      );
    const extraRows = groupExtras(extras).map((row) =>
      row.map((b) => ({ name: b.name, url: b.url, style: b.style || undefined })),
    );
    const channelYs = [...byRow.keys()].sort((a, b) => a - b);
    const reactionsAfterRow = useChannel
      ? channelYs.filter((y) => y < Math.max(0, channel?.reactionPosition ?? 0)).length
      : undefined;
    return {
      previewRows: [...channelRows, ...extraRows] as PreviewButton[][],
      previewReactionsAfterRow: reactionsAfterRow,
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channel, useChannel, extras]);


  if (!open) return null;

  const reactions = reactionSlots.filter(Boolean);
  const caption = useChannel ? (channel?.defaultCaption?.caption ?? "") : "";

  const mediaKind = !media
    ? null
    : media.type.startsWith("image/") && media.type !== "image/gif"
      ? "photo"
      : media.type.startsWith("video/")
        ? "video"
        : "document";

  const buildPayload = (): PostPayload => ({
    text: text.trim(),
    useChannelCaptionButtons: useChannel,
    extraButtons: extras.map((b) => ({
      nameButton: b.name,
      buttonUrl: b.url,
      style: b.style || undefined,
      row: b.row,
    })),
    reactionsEnabled,
    reactions: reactionsEnabled ? reactions : [],
  });

  const snapshot = (): PostSnapshot | null => {
    if (!channel) return null;
    const payload = buildPayload();
    return {
      channelId: channel.id,
      payload,
      media,
      fingerprint: JSON.stringify({
        channelId: channel.id,
        payload,
        media: media ? [media.name, media.size, media.lastModified] : null,
      }),
    };
  };

  /** Gera (ou reusa, se o conteúdo não mudou) o código PostBuilder. */
  const generateCode = async (snap: PostSnapshot): Promise<string> => {
    if (pbCode && pbCode.fingerprint === snap.fingerprint) return pbCode.code;
    const session = await createPostBuilderCode(snap.channelId, snap.payload, snap.media);
    setPbCode({ code: session.code, fingerprint: snap.fingerprint });
    return session.code;
  };

  const showCode = async () => {
    const snap = snapshot();
    if (!snap || pbLoading) return;
    setPbLoading(true);
    try {
      await generateCode(snap);
      setPbVisible(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao gerar o código.");
    } finally {
      setPbLoading(false);
    }
  };

  const copyCode = async (code: string) => {
    try {
      await navigator.clipboard.writeText(code);
      toast.success("Código copiado");
    } catch {
      toast.error("Não foi possível copiar o código.");
    }
  };

  const handleClose = () => {
    // Fechar esconde o código; reabrir mostra só o botão de novo.
    setPbVisible(false);
    onClose();
  };

  const backToCompose = () => {
    setPbVisible(false);
    setStep("compose");
  };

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

  const validatePost = (): boolean => {
    if (!channel) {
      toast.error("Selecione um canal para publicar.");
      return false;
    }
    if (!text.trim() && !media) {
      toast.error("Escreva um texto ou anexe uma mídia para publicar.");
      return false;
    }
    return true;
  };

  const clearDraft = () => {
    setText("");
    setMedia(null);
    setExtras([]);
    setScheduleChoice(defaultScheduleChoice());
    reactionsTouched.current = false;
    setDraftKey((k) => k + 1);
  };

  /** Código da tela de sucesso: reusa o já gerado se o conteúdo é o
   * mesmo; senão pede um novo. Erro vira toast e não trava nada. */
  const successCode = async (snap: PostSnapshot): Promise<string | null> => {
    try {
      return await generateCode(snap);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao gerar o código.");
      return null;
    }
  };

  const publish = async () => {
    const snap = snapshot();
    if (!snap || !channel || busy) return;
    setBusy(true);
    try {
      await publishPost(snap.channelId, snap.payload, snap.media);
      toast.success("Post publicado");
      const code = await successCode(snap);
      setSuccessInfo({
        kind: "published",
        channelTitle: channel.title || "sem nome",
        code,
        snapshot: snap,
      });
      setPbVisible(false);
      clearDraft();
      setStep("success");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao publicar o post.");
    } finally {
      setBusy(false);
    }
  };

  const scheduleWhen = parseDateTime(scheduleChoice.date, scheduleChoice.time);
  const scheduleInvalid =
    scheduleChoice.type === "once"
      ? !scheduleWhen || scheduleWhen.getTime() <= Date.now()
      : !scheduleChoice.time;
  const scheduleSummary = formatScheduleChoice(scheduleChoice);

  const confirmSchedule = async () => {
    const snap = snapshot();
    if (!snap || busy || scheduleInvalid) return;
    const payload: PostPayload = {
      ...snap.payload,
      schedule: {
        type: scheduleChoice.type,
        ...(scheduleChoice.type === "once" && scheduleWhen
          ? { scheduledAt: scheduleWhen.toISOString() }
          : { scheduleTime: scheduleChoice.time }),
        ...(scheduleChoice.type === "weekly" ? { weekday: scheduleChoice.weekday } : {}),
      },
    };
    setBusy(true);
    try {
      await schedulePost(snap.channelId, payload, snap.media);
      toast.success("Post agendado");
      onSchedulesChanged?.();
      const code = await successCode(snap);
      setSuccessInfo({
        kind: "scheduled",
        channelTitle: channel?.title || "sem nome",
        summary: scheduleSummary,
        code,
        snapshot: snap,
      });
      setPbVisible(false);
      clearDraft();
      setStep("success");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao agendar o post.");
    } finally {
      setBusy(false);
    }
  };

  const retrySuccessCode = async () => {
    if (!successInfo || pbLoading) return;
    setPbLoading(true);
    try {
      const code = await generateCode(successInfo.snapshot);
      setSuccessInfo({ ...successInfo, code });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao gerar o código.");
    } finally {
      setPbLoading(false);
    }
  };

  const title =
    step === "compose"
      ? "Novo post"
      : step === "confirm"
        ? "Confirmar envio"
        : step === "schedule" || step === "scheduleConfirm"
          ? "Agendar post"
          : successInfo?.kind === "scheduled"
            ? "Post agendado"
            : "Post publicado";
  const subtitle =
    step === "confirm" && channel
      ? `Enviar para o canal ${channel.title || "sem nome"}?`
      : step === "scheduleConfirm"
        ? `Agendar para ${scheduleSummary}?`
        : step === "schedule" && channel
          ? `No canal ${channel.title || "sem nome"}`
          : undefined;

  const footer =
    step === "compose" ? (
      <div className="grid grid-cols-[1fr_1.4fr] gap-2.5">
        <button
          type="button"
          onClick={() => {
            if (validatePost()) setStep("schedule");
          }}
          className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] active:scale-[0.99]"
        >
          <CalendarClock size={19} />
          Agendar
        </button>
        <button
          type="button"
          onClick={() => {
            if (!validatePost()) return;
            setPbVisible(false);
            setStep("confirm");
          }}
          className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99]"
        >
          <Send size={19} />
          Publicar
        </button>
      </div>
    ) : step === "confirm" ? (
      <div className="grid grid-cols-[1fr_1.6fr] gap-2.5">
        <button
          type="button"
          disabled={busy}
          onClick={backToCompose}
          className="flex min-h-[56px] items-center justify-center rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
        >
          Voltar
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => void publish()}
          className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-60"
        >
          {busy ? <Loader2 size={19} className="animate-spin" /> : <Send size={19} />}
          {busy ? "Enviando…" : "Confirmar e enviar"}
        </button>
      </div>
    ) : step === "schedule" ? (
      <div className="grid grid-cols-[1fr_1.6fr] gap-2.5">
        <button
          type="button"
          onClick={backToCompose}
          className="flex min-h-[56px] items-center justify-center rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)]"
        >
          Voltar
        </button>
        <button
          type="button"
          disabled={scheduleInvalid}
          onClick={() => {
            setPbVisible(false);
            setStep("scheduleConfirm");
          }}
          className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-50"
        >
          <CalendarClock size={19} />
          Confirmar horário
        </button>
      </div>
    ) : step === "scheduleConfirm" ? (
      <div className="grid grid-cols-[0.8fr_1.7fr] gap-2.5">
        <button
          type="button"
          disabled={busy}
          onClick={() => {
            // Voltar preserva post e horário; código some de novo.
            setPbVisible(false);
            setStep("schedule");
          }}
          className="flex min-h-[56px] items-center justify-center rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
        >
          Voltar
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => void confirmSchedule()}
          className="flex min-h-[56px] items-center justify-center gap-2 whitespace-nowrap rounded-full bg-[var(--accent)] px-3 text-[15px] font-extrabold text-[var(--on-accent)] active:scale-[0.99] disabled:opacity-60"
        >
          {busy ? (
            <Loader2 size={18} className="shrink-0 animate-spin" />
          ) : (
            <CalendarClock size={18} className="shrink-0" />
          )}
          {busy ? (media ? "Preparando mídia…" : "Agendando…") : "Confirmar agendamento"}
        </button>
      </div>
    ) : (
      <button
        type="button"
        onClick={handleClose}
        className="flex min-h-[56px] w-full items-center justify-center rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] active:scale-[0.99]"
      >
        Fechar
      </button>
    );

  const preview = channel && (
    <div className="flex flex-col gap-3">
      <TelegramPreview
        channel={channel}
        text={text.trim()}
        caption={caption}
        media={
          media && mediaKind
            ? {
                kind: mediaKind,
                url: mediaUrl,
                name: media.name,
                sizeLabel: formatBytes(media.size),
              }
            : null
        }
        buttonRows={previewRows}
        reactions={reactionsEnabled ? reactions : []}
        reactionsAfterRow={previewReactionsAfterRow}
      />
      <PostBuilderCode
        code={pbVisible ? (pbCode?.code ?? null) : null}
        loading={pbLoading}
        preparing={Boolean(media)}
        onGenerate={() => void showCode()}
        onCopy={(code) => void copyCode(code)}
      />
    </div>
  );

  return (
    <BottomSheet
      ariaLabel={title}
      title={step === "success" ? undefined : title}
      subtitle={subtitle}
      onClose={handleClose}
      footer={footer}
      resetScrollKey={step}
      compact={step === "success"}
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
      ) : step === "success" && successInfo ? (
        <div className="flex flex-col items-center gap-2.5 text-center">
          <span className="flex size-12 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
            <Check size={24} strokeWidth={2.5} />
          </span>
          <div>
            <p className="text-[17px] font-black leading-snug text-[var(--text)]">
              {successInfo.kind === "scheduled"
                ? `Agendado no canal ${successInfo.channelTitle}`
                : `Publicado no canal ${successInfo.channelTitle}`}
            </p>
            {successInfo.summary && (
              <p className="mt-1 font-semibold text-[var(--dim)]">{successInfo.summary}</p>
            )}
          </div>
          <p className="text-[15px] font-semibold leading-snug text-[var(--dim)]">
            Quer reutilizar este post em qualquer chat? Use o código PostBuilder:
          </p>
          <div className="w-full">
            <PostBuilderCode
              code={successInfo.code}
              loading={pbLoading}
              preparing={Boolean(successInfo.snapshot.media)}
              onGenerate={() => void retrySuccessCode()}
              onCopy={(code) => void copyCode(code)}
            />
          </div>
        </div>
      ) : step === "confirm" || step === "scheduleConfirm" ? (
        preview
      ) : step === "schedule" ? (
        <SchedulePanel choice={scheduleChoice} onChange={setScheduleChoice} invalid={scheduleInvalid} />
      ) : (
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

          {/* Texto do post: mesmo editor das legendas, sem autofocus */}
          <RichTextEditor
            key={`editor-${draftKey}`}
            value={text}
            onChange={setText}
            rows={6}
            placeholder="Escreva seu post..."
            ariaLabel="Texto do post"
            insertRef={insertTextRef}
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
                    // Insere no cursor do editor; sem editor, no fim.
                    if (insertTextRef.current) insertTextRef.current(emoji);
                    else setText((prev) => prev + emoji);
                  }}
                  className="flex size-11 items-center justify-center rounded-full bg-[var(--surface-soft)] text-xl active:scale-95"
                >
                  {emoji}
                </button>
              ))}
            </div>
          )}

          {/* Botões extras só desse post, em linhas de 1 a 3 */}
          <ExtraButtonsEditor key={`extras-${draftKey}`} extras={extras} onChange={setExtras} />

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
          <div className="flex min-h-[52px] items-center gap-3 rounded-[18px] bg-[var(--surface-soft)] px-4 py-2.5">
            <span className="min-w-0 flex-1 truncate whitespace-nowrap text-[15px] font-extrabold text-[var(--text)]">
              Usar legenda e botões do canal
            </span>
            <Switch label="Usar legenda e botões do canal" checked={useChannel} onChange={setUseChannel} />
          </div>
        </div>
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

/* Ação discreta do código PostBuilder: pill surface-soft de
 * largura total abaixo da mini-tela; gerado, mostra o código
 * inteiro centralizado, Copiar e a instrução de uso. */
function PostBuilderCode({
  code,
  loading,
  preparing = false,
  onGenerate,
  onCopy,
}: {
  code: string | null;
  loading: boolean;
  /** Com mídia, o tempo de gerar é o staging dela no Telegram. */
  preparing?: boolean;
  onGenerate: () => void;
  onCopy: (code: string) => void;
}) {
  if (!code) {
    return (
      <button
        type="button"
        disabled={loading}
        onClick={onGenerate}
        className="flex min-h-[48px] w-full items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] px-4 font-extrabold text-[var(--accent)] active:scale-[0.99] disabled:opacity-60"
      >
        {loading ? <Loader2 size={17} className="animate-spin" /> : <Code2 size={17} />}
        {loading ? (preparing ? "Preparando mídia…" : "Gerando código…") : "Gerar código PostBuilder"}
      </button>
    );
  }
  return (
    <div className="flex flex-col items-center gap-2.5 rounded-[20px] bg-[var(--surface-soft)] p-3.5 text-center">
      <code className="w-full select-all break-all font-mono text-[15px] font-bold leading-snug text-[var(--text)]">
        {code}
      </code>
      <button
        type="button"
        onClick={() => onCopy(code)}
        className="flex min-h-[40px] items-center gap-1.5 rounded-full bg-[var(--accent)] px-6 font-extrabold text-[var(--on-accent)] active:scale-95"
      >
        <Copy size={15} />
        Copiar
      </button>
      <p className="text-sm font-semibold leading-relaxed text-[var(--dim)]">
        Cole em qualquer chat do Telegram para enviar este post
      </p>
    </div>
  );
}

/* Painel Agendar: tipo Uma vez/Diário/Semanal, atalhos, data/hora
 * nativos e resumo legível. Data passada: caixa vermelha, sem
 * texto de erro, e o Confirmar horário fica bloqueado. */
function SchedulePanel({
  choice,
  onChange,
  invalid,
}: {
  choice: ScheduleChoice;
  onChange: (choice: ScheduleChoice) => void;
  invalid: boolean;
}) {
  const shortcut = (date: Date) =>
    onChange({
      type: "once",
      date: toDateInputValue(date),
      time: toTimeInputValue(date),
      weekday: date.getDay(),
    });

  const shortcuts: { label: string; date: () => Date }[] = [
    { label: "Em 1 hora", date: () => new Date(Date.now() + 60 * 60 * 1000) },
    {
      label: "Amanhã 9h",
      date: () => {
        const d = addDays(new Date(), 1);
        d.setHours(9, 0, 0, 0);
        return d;
      },
    },
    {
      label: "Hoje 19h",
      date: () => {
        const d = new Date();
        d.setHours(19, 0, 0, 0);
        return d;
      },
    },
  ];

  const types: { id: ScheduleChoice["type"]; label: string }[] = [
    { id: "once", label: "Uma vez" },
    { id: "daily", label: "Diário" },
    { id: "weekly", label: "Semanal" },
  ];

  const inputClass = (red: boolean) =>
    `min-h-[56px] w-full rounded-[16px] bg-[var(--surface-soft)] px-4 font-bold text-[var(--text)] outline-none ${
      red
        ? "ring-2 ring-[var(--error-accent)] focus:ring-2 focus:ring-[var(--error-accent)]"
        : "focus:ring-2 focus:ring-[var(--accent)]"
    }`;

  return (
    <div className="flex flex-col gap-5">
      <div
        className="grid grid-cols-3 gap-1 rounded-full bg-[var(--surface-soft)] p-1"
        role="radiogroup"
        aria-label="Tipo de agendamento"
      >
        {types.map((type) => (
          <button
            key={type.id}
            type="button"
            role="radio"
            aria-checked={choice.type === type.id}
            onClick={() => onChange({ ...choice, type: type.id })}
            className={`min-h-[44px] rounded-full font-extrabold active:scale-[0.98] ${
              choice.type === type.id
                ? "bg-[var(--accent)] text-[var(--on-accent)]"
                : "text-[var(--text)]"
            }`}
          >
            {type.label}
          </button>
        ))}
      </div>

      <div className="flex flex-wrap gap-2" aria-label="Atalhos de horário">
        {shortcuts.map((item) => (
          <button
            key={item.label}
            type="button"
            onClick={() => shortcut(item.date())}
            className="min-h-[44px] rounded-full bg-[var(--surface-soft)] px-4 text-sm font-extrabold text-[var(--accent)] active:scale-95"
          >
            {item.label}
          </button>
        ))}
      </div>

      {choice.type === "weekly" && (
        <div className="grid grid-cols-7 gap-1.5" role="radiogroup" aria-label="Dia da semana">
          {WEEKDAY_SHORT.map((label, weekday) => (
            <button
              key={label}
              type="button"
              role="radio"
              aria-checked={choice.weekday === weekday}
              onClick={() => onChange({ ...choice, weekday })}
              className={`min-h-[48px] rounded-full text-sm font-extrabold active:scale-95 ${
                choice.weekday === weekday
                  ? "bg-[var(--accent)] text-[var(--on-accent)]"
                  : "bg-[var(--surface-soft)] text-[var(--text)]"
              }`}
            >
              {label}
            </button>
          ))}
        </div>
      )}

      <div className={choice.type === "once" ? "grid grid-cols-2 gap-2.5" : undefined}>
        {choice.type === "once" && (
          <label className="block">
            <span className="mb-2 block text-sm font-bold text-[var(--dim)]">
              Data
            </span>
            <input
              type="date"
              value={choice.date}
              aria-label="Data do agendamento"
              aria-invalid={invalid || undefined}
              onChange={(e) => onChange({ ...choice, date: e.target.value })}
              className={inputClass(invalid)}
            />
          </label>
        )}
        <label className="block">
          <span className="mb-2 block text-sm font-bold text-[var(--dim)]">
            Hora
          </span>
          <input
            type="time"
            value={choice.time}
            aria-label="Hora do agendamento"
            aria-invalid={invalid || undefined}
            onChange={(e) => onChange({ ...choice, time: e.target.value })}
            className={inputClass(invalid)}
          />
        </label>
      </div>

      <div className="flex items-center gap-3 rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5">
        <CalendarClock size={20} className="shrink-0 text-[var(--accent)]" />
        <span className="min-w-0">
          <span className="block font-black leading-snug text-[var(--text)]">
            {choice.type === "daily"
              ? "Envio diário"
              : choice.type === "weekly"
                ? "Envio semanal"
                : "Envio agendado"}
          </span>
          <span className="block font-semibold leading-snug text-[var(--dim)]">
            {formatScheduleChoice(choice)}
          </span>
        </span>
      </div>
    </div>
  );
}

/* ── Botões extras em linhas de 1 a 3 ─────────────────────────────
 * Arrastar um sobre outro junta lado a lado (esquerda/direita pelo
 * lado do dedo, máximo 3 por linha; linha cheia não encaixa),
 * arrastar entre linhas separa/reordena, dentro da linha reordena.
 * Clone flutuante + indicadores; o clique pós-arrasto é suprimido
 * (toque curto é tratado no pointerup sem arrasto). Toque curto
 * edita nome/destino/cor mantendo a posição, com Remover; o X
 * remove direto. */

type DropTarget =
  | { type: "join"; targetId: string; side: "left" | "right" }
  | { type: "blocked"; targetId: string }
  | { type: "newRow"; index: number };

interface ExtraDrag {
  id: string;
  pointerId: number;
  startX: number;
  startY: number;
  x: number;
  y: number;
  width: number;
  height: number;
  sheetX: number;
  sheetY: number;
  grabX: number;
  grabY: number;
  active: boolean;
  drop: DropTarget | null;
}

function ExtraButtonsEditor({
  extras,
  onChange,
}: {
  extras: ExtraButton[];
  onChange: (extras: ExtraButton[]) => void;
}) {
  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [destination, setDestination] = useState("");
  const [style, setStyle] = useState<ButtonStyle>("");
  const [drag, setDrag] = useState<ExtraDrag | null>(null);
  const dragRef = useRef<ExtraDrag | null>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  const rows = groupExtras(extras);
  const draggingExtra = drag ? extras.find((b) => b.id === drag.id) : undefined;
  const formValid = name.trim().length > 0 && destinationState(destination) === "valid";

  const openAdd = () => {
    if (extras.length >= MAX_EXTRA_BUTTONS) {
      toast.error(`Máximo de ${MAX_EXTRA_BUTTONS} botões extras por post.`);
      return;
    }
    setEditingId(null);
    setName("");
    setDestination("");
    setStyle("");
    setFormOpen(true);
  };

  const openEdit = (extra: ExtraButton) => {
    setEditingId(extra.id);
    setName(extra.name);
    setDestination(displayDestination(extra.url));
    setStyle(extra.style);
    setFormOpen(true);
  };

  const closeForm = () => {
    setFormOpen(false);
    setEditingId(null);
  };

  const submitForm = () => {
    const url = normalizeDestination(destination);
    if (!name.trim() || !url) return;
    if (editingId) {
      onChange(
        extras.map((b) =>
          b.id === editingId ? { ...b, name: name.trim(), url, style } : b,
        ),
      );
    } else {
      const nextRow = rows.length;
      onChange([
        ...extras,
        {
          id: `extra-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
          name: name.trim(),
          url,
          style,
          row: nextRow,
        },
      ]);
    }
    closeForm();
  };

  const removeExtra = (id: string) => {
    onChange(flattenRows(groupExtras(extras.filter((b) => b.id !== id))));
    if (editingId === id) closeForm();
  };

  const applyDrop = (dragId: string, drop: DropTarget) => {
    const currentRows = groupExtras(extras);
    const fromRowIndex = currentRows.findIndex((row) => row.some((b) => b.id === dragId));
    const dragged = extras.find((b) => b.id === dragId);
    if (!dragged || fromRowIndex < 0) return;
    const fromRowEmptied = currentRows[fromRowIndex].length === 1;
    const without = currentRows
      .map((row) => row.filter((b) => b.id !== dragId))
      .filter((row) => row.length > 0);

    if (drop.type === "join") {
      const targetRowIndex = without.findIndex((row) => row.some((b) => b.id === drop.targetId));
      if (targetRowIndex < 0 || without[targetRowIndex].length >= MAX_PER_ROW) return;
      const targetIndex = without[targetRowIndex].findIndex((b) => b.id === drop.targetId);
      const insertAt = targetIndex + (drop.side === "right" ? 1 : 0);
      without[targetRowIndex] = [
        ...without[targetRowIndex].slice(0, insertAt),
        dragged,
        ...without[targetRowIndex].slice(insertAt),
      ];
      onChange(flattenRows(without));
    } else if (drop.type === "newRow") {
      let index = drop.index;
      if (fromRowEmptied && fromRowIndex < index) index -= 1;
      index = Math.max(0, Math.min(index, without.length));
      without.splice(index, 0, [dragged]);
      onChange(flattenRows(without));
    }
  };

  const computeDrop = (clientX: number, clientY: number, dragId: string): DropTarget | null => {
    const el = document.elementFromPoint(clientX, clientY);
    const item = el?.closest<HTMLElement>("[data-extra-id]");
    if (item && item.dataset.extraId && item.dataset.extraId !== dragId) {
      const targetId = item.dataset.extraId;
      const rect = item.getBoundingClientRect();
      const targetRow = rows.find((row) => row.some((b) => b.id === targetId));
      const sameRow = targetRow?.some((b) => b.id === dragId) ?? false;
      if (targetRow && targetRow.length >= MAX_PER_ROW && !sameRow) {
        return { type: "blocked", targetId };
      }
      return {
        type: "join",
        targetId,
        side: clientX < rect.left + rect.width / 2 ? "left" : "right",
      };
    }
    // Entre linhas (ou acima da primeira/abaixo da última): separa.
    const container = containerRef.current;
    if (!container) return null;
    const containerRect = container.getBoundingClientRect();
    if (clientX < containerRect.left - 12 || clientX > containerRect.right + 12) return null;
    const rowEls = [...container.querySelectorAll<HTMLElement>("[data-extra-row]")];
    for (let i = 0; i < rowEls.length; i++) {
      const rect = rowEls[i].getBoundingClientRect();
      if (clientY < rect.top) {
        return clientY > rect.top - 48 ? { type: "newRow", index: i } : null;
      }
      if (clientY <= rect.bottom) return null; // dentro da linha, fora de botão
    }
    const last = rowEls[rowEls.length - 1]?.getBoundingClientRect();
    if (last && clientY > last.bottom && clientY < last.bottom + 48) {
      return { type: "newRow", index: rowEls.length };
    }
    return null;
  };

  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>, extra: ExtraButton) => {
    if (dragRef.current) return;
    if (event.pointerType === "mouse" && event.button !== 0) return;
    const rect = event.currentTarget.getBoundingClientRect();
    // Clone fixed dentro da sheet com transform é relativo a ela:
    // compensar a origem da sheet e preservar o ponto de pegada,
    // senão o clone fica deslocado do dedo (mesma correção da
    // grade de botões padrão).
    const sheet = event.currentTarget.closest(".bs-sheet")?.getBoundingClientRect();
    const state: ExtraDrag = {
      id: extra.id,
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      x: event.clientX,
      y: event.clientY,
      width: rect.width,
      height: rect.height,
      sheetX: sheet ? sheet.left : 0,
      sheetY: sheet ? sheet.top : 0,
      grabX: event.clientX - rect.left,
      grabY: event.clientY - rect.top,
      active: false,
      drop: null,
    };
    dragRef.current = state;
    setDrag(state);
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const current = dragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    const moved = Math.hypot(event.clientX - current.startX, event.clientY - current.startY);
    const active = current.active || moved > 10;
    const sheet = event.currentTarget.closest(".bs-sheet")?.getBoundingClientRect();
    const next: ExtraDrag = {
      ...current,
      x: event.clientX,
      y: event.clientY,
      sheetX: sheet ? sheet.left : current.sheetX,
      sheetY: sheet ? sheet.top : current.sheetY,
      active,
      drop: active ? computeDrop(event.clientX, event.clientY, current.id) : null,
    };
    dragRef.current = next;
    setDrag(next);
  };

  const onPointerUp = (event: React.PointerEvent<HTMLDivElement>, extra: ExtraButton) => {
    const current = dragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    dragRef.current = null;
    setDrag(null);
    if (!current) return;
    if (!current.active) {
      // Toque curto edita. O clique que o navegador dispara depois
      // de um arrasto não tem handler aqui: fica suprimido.
      openEdit(extra);
      return;
    }
    if (current.drop && current.drop.type !== "blocked") applyDrop(current.id, current.drop);
  };

  const onPointerCancel = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!dragRef.current || event.pointerId !== dragRef.current.pointerId) return;
    dragRef.current = null;
    setDrag(null);
  };

  const dropLine = (index: number) =>
    drag?.active && drag.drop?.type === "newRow" && drag.drop.index === index ? (
      // Margens negativas cancelam a altura: indicar não desloca as linhas.
      <div aria-hidden className="-my-[5px] h-1 rounded-full bg-[var(--accent)]" />
    ) : null;

  return (
    <section aria-label="Botões extras" className="flex flex-col gap-3">
      <div className="flex items-baseline gap-3">
        <h4 className="shrink-0 font-black text-[var(--text)]">Botões extras</h4>
        {extras.length > 0 && (
          <p className="min-w-0 flex-1 truncate text-right text-sm font-semibold text-[var(--dim)]">
            {extras.length >= 2 ? "Arraste para reordenar" : "Toque no botão para editar"}
          </p>
        )}
      </div>

      {extras.length > 0 && (
        <div ref={containerRef} className="flex flex-col gap-1.5">
          {rows.map((row, rowIndex) => (
            <div key={`row-${rowIndex}`} className="flex flex-col gap-1.5">
              {dropLine(rowIndex)}
              <div data-extra-row={rowIndex} className="flex gap-1">
                {row.map((extra) => {
                  const isDragging = drag?.active && drag.id === extra.id;
                  const joinSide =
                    drag?.active && drag.drop?.type === "join" && drag.drop.targetId === extra.id
                      ? drag.drop.side
                      : null;
                  const blocked =
                    drag?.active && drag.drop?.type === "blocked" && drag.drop.targetId === extra.id;
                  return (
                    <div
                      key={extra.id}
                      data-extra-id={extra.id}
                      role="button"
                      tabIndex={0}
                      aria-label={`Botão extra ${extra.name}. Enter edita, setas reordenam, arraste para juntar ou separar.`}
                      onPointerDown={(e) => onPointerDown(e, extra)}
                      onPointerMove={onPointerMove}
                      onPointerUp={(e) => onPointerUp(e, extra)}
                      onPointerCancel={onPointerCancel}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          openEdit(extra);
                          return;
                        }
                        // Setas reordenam sem arrastar (acessível).
                        if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
                        e.preventDefault();
                        const flat = [...extras];
                        const index = flat.findIndex((b) => b.id === extra.id);
                        const target = index + (e.key === "ArrowLeft" ? -1 : 1);
                        if (index < 0 || target < 0 || target >= flat.length) return;
                        const a = flat[index];
                        const b = flat[target];
                        flat[index] = { ...b, row: a.row };
                        flat[target] = { ...a, row: b.row };
                        onChange(flattenRows(groupExtras(flat)));
                      }}
                      className={`relative flex h-11 min-w-0 flex-1 touch-none select-none items-center rounded-[14px] bg-[var(--surface-soft)] px-8 text-sm font-bold text-[var(--text)] ${
                        isDragging ? "opacity-35" : ""
                      } ${blocked ? "ring-2 ring-[var(--error-accent)]" : ""}`}
                    >
                      {joinSide && (
                        <span
                          aria-hidden
                          className={`absolute top-1/2 z-10 h-8 w-1 -translate-y-1/2 rounded-full bg-[var(--accent)] ${
                            joinSide === "left" ? "-left-[3px]" : "-right-[3px]"
                          }`}
                        />
                      )}
                      <span
                        aria-hidden
                        className="pointer-events-none absolute left-2 text-[15px] leading-none tracking-[-2px] text-[var(--dim)]"
                      >
                        ⠿
                      </span>
                      {styleDotColor(extra.style) && (
                        <span
                          aria-hidden
                          className="pointer-events-none absolute left-7 size-2 shrink-0 rounded-full"
                          style={{ background: styleDotColor(extra.style) ?? undefined }}
                        />
                      )}
                      <span className="pointer-events-none w-full truncate text-center">
                        {extra.name}
                      </span>
                      <button
                        type="button"
                        aria-label={`Remover botão extra ${extra.name}`}
                        onPointerDown={(e) => e.stopPropagation()}
                        onClick={(e) => {
                          e.stopPropagation();
                          removeExtra(extra.id);
                        }}
                        className="absolute right-1.5 flex size-6 min-h-6 shrink-0 items-center justify-center rounded-full bg-[var(--border)] text-[var(--dim)] active:scale-90"
                      >
                        <X size={12} strokeWidth={2.5} />
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>
          ))}
          {dropLine(rows.length)}
        </div>
      )}

      {drag?.active && draggingExtra && (
        <span
          aria-hidden
          className="pointer-events-none fixed z-[60] flex items-center rounded-[14px] bg-[var(--surface-soft)] px-8 text-sm font-bold text-[var(--text)] shadow-2xl ring-1 ring-[var(--border)]"
          style={{
            width: drag.width,
            height: drag.height,
            left: drag.x - drag.sheetX - drag.grabX,
            top: drag.y - drag.sheetY - drag.grabY,
          }}
        >
          <span className="absolute left-2 text-[15px] leading-none tracking-[-2px] text-[var(--dim)]">
            ⠿
          </span>
          {styleDotColor(draggingExtra.style) && (
            <span
              className="absolute left-7 size-2 shrink-0 rounded-full"
              style={{ background: styleDotColor(draggingExtra.style) ?? undefined }}
            />
          )}
          <span className="w-full truncate text-center">{draggingExtra.name}</span>
        </span>
      )}

      {formOpen ? (
        <div className="flex flex-col gap-2.5 rounded-[18px] bg-[var(--surface-soft)] p-4">
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Nome do botão"
            maxLength={64}
            aria-label="Nome do botão extra"
            className="min-h-[50px] w-full rounded-[14px] bg-[var(--surface)] px-4 font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
          />
          <DestinationInput
            value={destination}
            onChange={setDestination}
            ariaLabel="Destino do botão extra"
            className="min-h-[50px] rounded-[14px] bg-[var(--surface)] px-4"
          />
          <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Cor do botão extra">
            {STYLE_OPTIONS.map((option) => (
              <button
                key={option.id || "padrao"}
                type="button"
                role="radio"
                aria-checked={style === option.id}
                onClick={() => setStyle(option.id)}
                className={`flex min-h-[42px] items-center justify-center gap-2 rounded-full bg-[var(--surface)] px-4 text-sm font-extrabold text-[var(--text)] ${
                  style === option.id ? "ring-2 ring-[var(--accent)]" : "ring-1 ring-[var(--border)]"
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
              onClick={closeForm}
              className="min-h-[50px] rounded-full bg-[var(--surface)] font-extrabold text-[var(--text)]"
            >
              Cancelar
            </button>
            <button
              type="button"
              disabled={!formValid}
              onClick={submitForm}
              className="min-h-[50px] rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] disabled:opacity-50"
            >
              {editingId ? "Salvar" : "Adicionar"}
            </button>
          </div>
          {editingId && (
            <button
              type="button"
              onClick={() => removeExtra(editingId)}
              className="flex min-h-[40px] items-center justify-center gap-1.5 self-center px-4 text-sm font-bold text-[var(--error-text)] active:scale-95"
            >
              <Trash2 size={15} />
              Remover botão
            </button>
          )}
        </div>
      ) : (
        <button
          type="button"
          onClick={openAdd}
          className="flex min-h-[50px] items-center justify-center gap-2 rounded-full border-2 border-dashed border-[var(--border)] font-extrabold text-[var(--dim)] active:scale-[0.99]"
        >
          <Plus size={18} />
          Adicionar botão
        </button>
      )}
    </section>
  );
}
