import { useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  FileText,
  Image as ImageIcon,
  Paperclip,
  Plus,
  Send,
  Trash2,
  Video,
  X,
} from "lucide-react";
import { sendAdminNotice, type NoticePayload } from "../api/admin";
import type { Channel, ChannelDTO, User } from "../types.generated";
import { destinationState, normalizeDestination } from "../lib/buttonDestination";
import { DestinationInput } from "./DestinationInput";
import { RichTextEditor } from "./RichTextEditor";
import { TelegramPreview, type PreviewMedia } from "./TelegramPreview";
import { toast } from "./Toast";
import { AdminHead, AdmSwitch, formatBytes } from "./adminShared";

/* Broadcast do Painel Admin em 6 passos (Alcance/Texto/Mídia/
 * Botões/Exclusão/Revisão), fiel ao mock aprovado: anexo do
 * dispositivo igual ao Novo post (foto 10 MB, vídeo/arquivo
 * 50 MB) ou URL/file_id, botões só URL (até 10, destino "Link ou
 * @username"), exclusão automática com teto de 48h quando inclui
 * usuários no privado e revisão com o MESMO TelegramPreview do
 * Novo post, com respiro até o resumo/ações. Confirmação dupla
 * (switch + janela) e Idempotency-Key por envio. */

const MAX_PHOTO_BYTES = 10 * 1024 * 1024;
const MAX_MEDIA_BYTES = 50 * 1024 * 1024;
const MAX_BUTTONS = 10;
const STEPS = ["Alcance", "Texto", "Mídia", "Botões", "Exclusão", "Revisão"] as const;

type AudienceId = "todos" | "canais" | "usuarios" | "suporte" | "ids-usuarios" | "ids-canais" | "single";
type MediaKindChoice = "none" | "photo" | "video" | "gif" | "document";

export interface BroadcastPreset {
  audience: AudienceId;
  targetId?: number;
  targetLabel?: string;
  message?: string;
}

interface DraftButton {
  name: string;
  dest: string;
}

function parseIds(text: string): number[] {
  return text
    .split(/[\s,;]+/)
    .map((part) => Number(part.trim()))
    .filter((id) => Number.isFinite(id) && id !== 0);
}

function formatDelete(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;
  return minutes % 60 === 0 ? `${minutes / 60}h` : `${Math.floor(minutes / 60)}h ${minutes % 60}min`;
}

export function AdminBroadcast({
  users,
  channels,
  preset,
  onBack,
  onDone,
}: {
  users: User[];
  channels: Channel[];
  preset?: BroadcastPreset | null;
  onBack: () => void;
  onDone: () => void;
}) {
  const [step, setStep] = useState(0);
  const [audience, setAudience] = useState<AudienceId>(preset?.audience ?? "todos");
  const [idsText, setIdsText] = useState("");
  const [message, setMessage] = useState(preset?.message ?? "");
  const [mediaKind, setMediaKind] = useState<MediaKindChoice>("none");
  const [mediaRef, setMediaRef] = useState("");
  const [mediaFile, setMediaFile] = useState<File | null>(null);
  const [mediaUrl, setMediaUrl] = useState("");
  const [buttons, setButtons] = useState<DraftButton[]>([]);
  const [btnName, setBtnName] = useState("");
  const [btnDest, setBtnDest] = useState("");
  const [delMode, setDelMode] = useState<string>("none");
  const [delHours, setDelHours] = useState("");
  const [delMinutes, setDelMinutes] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [finalConfirm, setFinalConfirm] = useState(false);
  const [sending, setSending] = useState(false);
  const idempotencyRef = useRef<string>("");
  const photoRef = useRef<HTMLInputElement>(null);
  const videoRef = useRef<HTMLInputElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!mediaFile) {
      setMediaUrl("");
      return;
    }
    const url = URL.createObjectURL(mediaFile);
    setMediaUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [mediaFile]);

  const activeUsers = useMemo(() => users.filter((u) => !u.is_blacklisted), [users]);
  const admins = useMemo(
    () => activeUsers.filter((u) => u.is_admin),
    [activeUsers],
  );
  const parsedIds = useMemo(() => parseIds(idsText), [idsText]);

  const audiences: { id: AudienceId; label: string; desc: string; count: number }[] = [
    ...(preset?.audience === "single"
      ? [
          {
            id: "single" as AudienceId,
            label: "Suporte",
            desc: preset.targetLabel || "Mensagem no privado do usuário",
            count: 1,
          },
        ]
      : []),
    { id: "todos", label: "Todos", desc: "Todos os usuários ativos do bot", count: activeUsers.length },
    { id: "canais", label: "Canais", desc: "Posta em todos os canais conectados", count: channels.length },
    {
      id: "usuarios",
      label: "Usuários",
      desc: "Usuários ativos com canal conectado",
      count: activeUsers.filter((u) => (u.channels?.length ?? 0) > 0).length,
    },
    { id: "suporte", label: "Suporte", desc: "Admins e owner, para testes e avisos internos", count: admins.length },
    { id: "ids-usuarios", label: "IDs de usuários", desc: "Lista manual de IDs de usuários", count: parsedIds.length },
    { id: "ids-canais", label: "IDs de canais", desc: "Lista manual de IDs de canais", count: parsedIds.length },
  ];
  const aud = audiences.find((a) => a.id === audience) ?? audiences[0];
  const needsIds = audience.startsWith("ids-");
  const includesUsers = audience !== "canais" && audience !== "ids-canais";

  const fileKind = !mediaFile
    ? null
    : mediaFile.type.startsWith("image/") && mediaFile.type !== "image/gif"
      ? "photo"
      : mediaFile.type.startsWith("video/")
        ? "video"
        : "document";
  const hasMedia = Boolean(mediaFile) || (mediaKind !== "none" && mediaRef.trim().length > 0);
  const limit = mediaFile || mediaKind !== "none" ? 1024 : 4096;
  const over = message.length > limit;

  const delCustomMin = (parseInt(delHours, 10) || 0) * 60 + (parseInt(delMinutes, 10) || 0);
  const delMin = delMode === "none" ? 0 : delMode === "custom" ? delCustomMin : Number(delMode);
  const delValid =
    delMode !== "custom" ||
    (delCustomMin > 0 && (parseInt(delMinutes, 10) || 0) <= 59 && (!includesUsers || delCustomMin <= 2820));
  const delAt = delMin > 0 ? new Date(Date.now() + delMin * 60000) : null;
  const delWhen = delAt
    ? (delAt.toDateString() === new Date().toDateString()
        ? "às "
        : `${String(delAt.getDate()).padStart(2, "0")}/${String(delAt.getMonth() + 1).padStart(2, "0")}, às `) +
      `${String(delAt.getHours()).padStart(2, "0")}:${String(delAt.getMinutes()).padStart(2, "0")}`
    : "";
  const delLabel = delMin > 0 ? `Em ${formatDelete(delMin)}, ${delWhen}` : "Não excluir";

  const attach = (file: File | undefined) => {
    if (!file) return;
    const isPhoto = file.type.startsWith("image/") && file.type !== "image/gif";
    const max = isPhoto ? MAX_PHOTO_BYTES : MAX_MEDIA_BYTES;
    if (file.size > max) {
      toast.error(`Arquivo muito grande: máximo de ${max >> 20} MB para ${isPhoto ? "foto" : "vídeo/arquivo"}.`);
      return;
    }
    setMediaFile(file);
    setMediaKind("none");
    setMediaRef("");
  };

  const canNext =
    step === 0
      ? aud.count > 0
      : step === 1
        ? message.trim().length > 0 && !over
        : step === 2
          ? (Boolean(mediaFile) || mediaKind === "none" || mediaRef.trim().length > 0) && !over
          : step === 4
            ? delValid
            : true;

  const next = () => {
    if (!canNext) {
      if (step !== 4) {
        toast.warning(
          step === 0
            ? "Informe pelo menos um destinatário."
            : step === 1
              ? over
                ? `A mensagem passa de ${limit} caracteres.`
                : "Escreva a mensagem do broadcast."
              : over
                ? "Com mídia, a mensagem vira legenda e o limite é 1024 caracteres. Volte e encurte a mensagem."
                : "Anexe um arquivo ou informe a URL/file_id da mídia.",
        );
      }
      return;
    }
    setStep((s) => Math.min(STEPS.length - 1, s + 1));
  };

  const addButton = () => {
    if (buttons.length >= MAX_BUTTONS) {
      toast.warning("Limite de 10 botões por broadcast.");
      return;
    }
    if (!btnName.trim()) {
      toast.warning("Dê um nome ao botão.");
      return;
    }
    if (destinationState(btnDest) !== "valid") return;
    setButtons((prev) => [...prev, { name: btnName.trim(), dest: btnDest.trim() }]);
    setBtnName("");
    setBtnDest("");
  };

  const buildPayload = (): NoticePayload => {
    const payload: NoticePayload = {
      message: message.trim(),
      buttons: buttons.map((b) => ({
        text: b.name,
        type: "url",
        value: normalizeDestination(b.dest) ?? b.dest,
      })),
    };
    if (delMin > 0) payload.deleteAfterMinutes = delMin;
    if (!mediaFile && mediaKind !== "none" && mediaRef.trim()) {
      payload.imageUrl = mediaRef.trim();
      payload.mediaType = mediaKind === "gif" ? "animation" : mediaKind === "document" ? "document" : mediaKind;
    }
    switch (audience) {
      case "single":
        payload.target = "single";
        payload.targetId = preset?.targetId;
        break;
      case "todos":
        payload.target = "users";
        break;
      case "canais":
        payload.target = "channels";
        break;
      case "usuarios":
        payload.target = "user_ids";
        payload.targetIds = activeUsers.filter((u) => (u.channels?.length ?? 0) > 0).map((u) => u.id);
        break;
      case "suporte":
        payload.target = "user_ids";
        payload.targetIds = admins.map((u) => u.id);
        break;
      case "ids-usuarios":
        payload.target = "user_ids";
        payload.targetIds = parsedIds;
        break;
      case "ids-canais":
        payload.target = "channel_ids";
        payload.targetIds = parsedIds;
        break;
    }
    return payload;
  };

  const send = async () => {
    if (sending) return;
    if (!idempotencyRef.current) {
      idempotencyRef.current =
        typeof crypto !== "undefined" && "randomUUID" in crypto
          ? crypto.randomUUID()
          : `bc-${Date.now()}-${Math.random().toString(36).slice(2)}`;
    }
    setSending(true);
    try {
      const result = await sendAdminNotice(buildPayload(), mediaFile, idempotencyRef.current);
      toast.success(
        `Broadcast enfileirado para ${result.enqueued} ${result.enqueued === 1 ? "destinatário" : "destinatários"}.` +
          (delMin > 0 ? ` Exclusão automática em ${formatDelete(delMin)}.` : ""),
      );
      idempotencyRef.current = "";
      setFinalConfirm(false);
      onDone();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao enviar o broadcast");
    } finally {
      setSending(false);
    }
  };

  const previewChannel = {
    id: -1000000000000,
    title: "FreddyCaptionBot",
    inviteUrl: "",
  } as ChannelDTO;
  const previewMedia: PreviewMedia | null = mediaFile
    ? {
        kind: fileKind ?? "document",
        url: fileKind === "photo" || fileKind === "video" ? mediaUrl || undefined : undefined,
        name: mediaFile.name,
        sizeLabel: formatBytes(mediaFile.size),
      }
    : mediaKind !== "none" && mediaRef.trim()
      ? {
          kind: mediaKind === "video" ? "video" : mediaKind === "document" ? "document" : "photo",
          url: /^https?:\/\//.test(mediaRef.trim()) ? mediaRef.trim() : undefined,
          name: mediaKind === "document" ? "Arquivo" : undefined,
        }
      : null;
  const mediaLabel = mediaFile
    ? `${fileKind === "photo" ? "Foto anexada" : fileKind === "video" ? "Vídeo anexado" : "Arquivo anexado"} · ${mediaFile.name}`
    : mediaKind === "none"
      ? "Sem mídia"
      : `${mediaKind === "photo" ? "Foto" : mediaKind === "video" ? "Vídeo" : mediaKind === "gif" ? "GIF" : "Arquivo"} via URL/file_id`;

  return (
    <section aria-label="Broadcast" className="adm-sec">
      <AdminHead title="Novo broadcast" sub="Aviso em massa pelo bot, passo a passo." onBack={onBack} />

      <div>
        <p className="adm-label" style={{ marginBottom: 8 }}>
          Passo {step + 1} de 6: {STEPS[step]}
        </p>
        <div className="adm-steps" aria-hidden>
          {STEPS.map((label, i) => (
            <span key={label} className={`adm-step${i <= step ? " adm-step-on" : ""}`}>
              <span className="adm-step-dot" style={{ display: "block" }} />
              <span className="adm-step-label">{label}</span>
            </span>
          ))}
        </div>
      </div>

      {step === 0 && (
        <div className="adm-card">
          <p className="adm-label">Quem recebe</p>
          <div className="adm-stack" role="radiogroup" aria-label="Quem recebe">
            {audiences.map((item) => (
              <button
                key={item.id}
                type="button"
                role="radio"
                aria-checked={audience === item.id}
                className="adm-radio"
                onClick={() => setAudience(item.id)}
              >
                <span className="adm-radio-dot" aria-hidden />
                <span className="adm-row-main">
                  <span className="adm-row-title">{item.label}</span>
                  <span className="adm-row-sub">{item.desc}</span>
                </span>
                <span className="adm-count">
                  {item.count} {item.count === 1 ? "destino" : "destinos"}
                </span>
              </button>
            ))}
          </div>
          {needsIds && (
            <div className="adm-field" style={{ marginTop: 14 }}>
              <p className="adm-label">{audience === "ids-usuarios" ? "IDs dos usuários" : "IDs dos canais"}</p>
              <textarea
                className="adm-textarea"
                rows={4}
                value={idsText}
                onChange={(e) => setIdsText(e.target.value)}
                placeholder={
                  audience === "ids-usuarios"
                    ? "Um ID por linha, ex.:\n812345671\n812345672"
                    : "Um ID por linha, ex.:\n-1001111111111\n-1002222222222"
                }
                aria-label="IDs dos destinatários"
                inputMode="numeric"
              />
              <p className="adm-hint">
                {parsedIds.length} {parsedIds.length === 1 ? "destinatário" : "destinatários"} na lista.
              </p>
            </div>
          )}
        </div>
      )}

      {step === 1 && (
        <div className="adm-card">
          <p className="adm-label">Mensagem</p>
          <RichTextEditor
            value={message}
            onChange={setMessage}
            rows={7}
            placeholder="Escreva o aviso… Formatação do Telegram é aceita."
            ariaLabel="Mensagem do broadcast"
          />
          <p className={`adm-counter${over ? " adm-counter-over" : ""}`}>
            {message.length} / {limit} caracteres{limit === 1024 ? " (limite com mídia)" : ""}
          </p>
        </div>
      )}

      {step === 2 && (
        <div className="adm-card">
          <p className="adm-label">Mídia opcional</p>
          {mediaFile ? (
            <div className="flex items-center gap-3 rounded-[18px] bg-[var(--surface-soft)] p-3">
              {fileKind === "photo" && mediaUrl ? (
                <img src={mediaUrl} alt="" className="h-14 w-14 shrink-0 rounded-[12px] object-cover" />
              ) : fileKind === "video" && mediaUrl ? (
                <video src={mediaUrl} className="h-14 w-14 shrink-0 rounded-[12px] object-cover" muted />
              ) : (
                <span className="flex h-14 w-14 shrink-0 items-center justify-center rounded-[12px] bg-[var(--surface)] text-[var(--accent)]">
                  <FileText size={24} />
                </span>
              )}
              <span className="min-w-0 flex-1">
                <span className="block truncate font-extrabold text-[var(--text)]">{mediaFile.name}</span>
                <span className="block text-sm font-semibold text-[var(--dim)]">{formatBytes(mediaFile.size)}</span>
              </span>
              <button
                type="button"
                aria-label="Remover mídia"
                onClick={() => setMediaFile(null)}
                className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[var(--surface)] text-[var(--text)] active:scale-95"
              >
                <X size={18} />
              </button>
            </div>
          ) : (
            <div className="flex items-center gap-3">
              <MediaPick label="Adicionar foto" onClick={() => photoRef.current?.click()}>
                <ImageIcon size={22} />
              </MediaPick>
              <MediaPick label="Adicionar vídeo" onClick={() => videoRef.current?.click()}>
                <Video size={22} />
              </MediaPick>
              <MediaPick label="Adicionar arquivo" onClick={() => fileRef.current?.click()}>
                <Paperclip size={22} />
              </MediaPick>
            </div>
          )}
          <input
            ref={photoRef}
            type="file"
            accept="image/*"
            className="hidden"
            onChange={(e) => {
              attach(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
          <input
            ref={videoRef}
            type="file"
            accept="video/*"
            className="hidden"
            onChange={(e) => {
              attach(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
          <input
            ref={fileRef}
            type="file"
            className="hidden"
            onChange={(e) => {
              attach(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
          <p className="adm-hint">
            Anexe do seu aparelho: foto até 10 MB, vídeo/arquivo até 50 MB. Com mídia, a mensagem vira legenda e o
            limite cai para 1024 caracteres.
          </p>
          {mediaFile ? (
            <p className="adm-hint">Para usar URL/file_id no lugar do anexo, remova o arquivo acima.</p>
          ) : (
            <>
              <p className="adm-label" style={{ marginTop: 16 }}>
                Ou URL / file_id
              </p>
              <div className="adm-grid2">
                <select
                  className="adm-select"
                  value={mediaKind}
                  aria-label="Tipo de mídia por URL ou file_id"
                  onChange={(e) => setMediaKind(e.target.value as MediaKindChoice)}
                >
                  <option value="none">Sem mídia</option>
                  <option value="photo">Foto</option>
                  <option value="video">Vídeo</option>
                  <option value="gif">GIF</option>
                  <option value="document">Arquivo</option>
                </select>
                <input
                  className="adm-input"
                  value={mediaRef}
                  disabled={mediaKind === "none"}
                  onChange={(e) => setMediaRef(e.target.value)}
                  placeholder="https://… ou file_id do Telegram"
                  aria-label="URL ou file_id da mídia"
                  autoComplete="off"
                  autoCapitalize="none"
                />
              </div>
              {hasMedia && <p className="adm-hint">Com mídia, a mensagem vira legenda e o limite cai para 1024 caracteres.</p>}
            </>
          )}
          {over && (
            <p className="adm-error-box" style={{ marginTop: 12 }}>
              Com mídia, a mensagem vira legenda e o limite é 1024 caracteres. Volte e encurte a mensagem.
            </p>
          )}
        </div>
      )}

      {step === 3 && (
        <div className="adm-card">
          <p className="adm-label">Botões de link (até 10)</p>
          {buttons.length === 0 ? (
            <p className="adm-hint" style={{ marginTop: 0 }}>
              Nenhum botão ainda. Broadcast sem botão também funciona.
            </p>
          ) : (
            <div className="adm-stack">
              {buttons.map((button, i) => (
                <div key={`${button.name}-${i}`} className="adm-radio" style={{ cursor: "default" }}>
                  <span className="adm-row-main">
                    <span className="adm-row-title">{button.name}</span>
                    <span className="adm-row-sub">{button.dest}</span>
                  </span>
                  <button
                    type="button"
                    aria-label={`Remover botão ${button.name}`}
                    onClick={() => setButtons((prev) => prev.filter((_, j) => j !== i))}
                    className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[var(--surface)] text-[var(--error-text)] active:scale-95"
                  >
                    <Trash2 size={18} />
                  </button>
                </div>
              ))}
            </div>
          )}
          <div className="adm-field" style={{ marginTop: 14 }}>
            <p className="adm-label">Nome do botão</p>
            <input
              className="adm-input"
              value={btnName}
              onChange={(e) => setBtnName(e.target.value)}
              placeholder="Ex.: Abrir canal"
              aria-label="Nome do botão"
              maxLength={64}
            />
          </div>
          <div className="adm-field">
            <p className="adm-label">Destino</p>
            <DestinationInput value={btnDest} onChange={setBtnDest} ariaLabel="Destino do botão" className="adm-input" />
          </div>
          <button
            type="button"
            className="adm-btn-soft"
            disabled={buttons.length >= MAX_BUTTONS || destinationState(btnDest) !== "valid" || !btnName.trim()}
            onClick={addButton}
          >
            <Plus size={18} /> Adicionar botão
          </button>
        </div>
      )}

      {step === 4 && (
        <div className="adm-card">
          <p className="adm-label">Excluir depois de</p>
          <div className="adm-stack" role="radiogroup" aria-label="Excluir a postagem depois de">
            {[
              { id: "none", label: "Não excluir" },
              { id: "30", label: "30 min" },
              { id: "60", label: "1h" },
              { id: "360", label: "6h" },
              { id: "720", label: "12h" },
              { id: "1440", label: "24h" },
              { id: "custom", label: "Personalizado" },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                role="radio"
                aria-checked={delMode === item.id}
                className="adm-radio"
                onClick={() => setDelMode(item.id)}
              >
                <span className="adm-radio-dot" aria-hidden />
                <span className="adm-row-main">
                  <span className="adm-row-title">{item.label}</span>
                </span>
              </button>
            ))}
          </div>
          <p className="adm-hint">
            {includesUsers
              ? "No privado, o Telegram só permite apagar a mensagem do bot em até 48h — com margem de segurança, o limite para este público é 47h."
              : "Só canais: onde o bot é admin, a exclusão pode passar de 48h."}
          </p>
          {delMode === "custom" && (
            <>
              <div className="adm-grid2" style={{ marginTop: 12 }}>
                <div>
                  <p className="adm-label">Horas</p>
                  <input
                    className={`adm-input${!delValid ? " adm-input-err" : ""}`}
                    type="number"
                    min="0"
                    value={delHours}
                    onChange={(e) => setDelHours(e.target.value)}
                    aria-label="Horas até excluir"
                    inputMode="numeric"
                  />
                </div>
                <div>
                  <p className="adm-label">Minutos</p>
                  <input
                    className={`adm-input${!delValid ? " adm-input-err" : ""}`}
                    type="number"
                    min="0"
                    max="59"
                    value={delMinutes}
                    onChange={(e) => setDelMinutes(e.target.value)}
                    aria-label="Minutos até excluir"
                    inputMode="numeric"
                  />
                </div>
              </div>
              {!delValid && (
                <p className="adm-error-box" style={{ marginTop: 12 }}>
                  {includesUsers && delCustomMin > 2820
                    ? "Este público inclui usuários no privado: o limite é 47h (margem das 48h do Telegram)."
                    : "Informe um tempo válido (minutos de 0 a 59)."}
                </p>
              )}
            </>
          )}
          {delMin > 0 && delValid && (
            <p className="adm-hint">
              Exclusão automática: <strong>{delLabel}</strong>
            </p>
          )}
        </div>
      )}

      {step === 5 && (
        <>
          <div className="adm-card adm-preview-card">
            <p className="adm-label">Prévia</p>
            <div className="tgs-embed">
              <TelegramPreview
                channel={previewChannel}
                text={message}
                media={previewMedia}
                buttonRows={buttons.map((b) => [
                  { name: b.name, url: normalizeDestination(b.dest) ?? b.dest },
                ])}
              />
            </div>
          </div>
          <div className="adm-card">
            <p className="adm-label">Resumo</p>
            <div className="adm-kv">
              <span className="adm-kv-k">Público</span>
              <span className="adm-kv-v">
                {aud.label} · {aud.count} {aud.count === 1 ? "destinatário" : "destinatários"}
              </span>
            </div>
            <div className="adm-kv">
              <span className="adm-kv-k">Mídia</span>
              <span className="adm-kv-v">{mediaLabel}</span>
            </div>
            <div className="adm-kv">
              <span className="adm-kv-k">Botões</span>
              <span className="adm-kv-v">{buttons.length}</span>
            </div>
            <div className="adm-kv">
              <span className="adm-kv-k">Exclusão automática</span>
              <span className="adm-kv-v">{delLabel}</span>
            </div>
            <div style={{ marginTop: 14 }}>
              <AdmSwitch
                label="Confirmo o público e a mensagem"
                desc="Confira a prévia antes de liberar o envio."
                checked={confirmed}
                onChange={setConfirmed}
              />
            </div>
          </div>
          {finalConfirm && (
            <div className="adm-confirm" role="alertdialog" aria-label="Enviar broadcast agora?">
              <p className="adm-confirm-title">Enviar broadcast agora?</p>
              <p className="adm-confirm-text">
                Vai para {aud.count} {aud.count === 1 ? "destinatário" : "destinatários"}.{" "}
                {delMin > 0
                  ? `A postagem será excluída automaticamente em ${formatDelete(delMin)} (${delWhen}).`
                  : "Sem exclusão automática: a postagem fica."}{" "}
                Depois de enfileirado, não dá para cancelar.
              </p>
              <div className="adm-grid2" style={{ marginTop: 14 }}>
                <button type="button" className="adm-btn-soft" onClick={() => setFinalConfirm(false)} disabled={sending}>
                  Voltar
                </button>
                <button type="button" className="adm-btn" onClick={() => void send()} disabled={sending}>
                  <Send size={17} /> {sending ? "Enviando…" : "Enviar broadcast"}
                </button>
              </div>
            </div>
          )}
        </>
      )}

      {!finalConfirm && (
      <div className="adm-grid2">
        <button
          type="button"
          className="adm-btn-soft"
          onClick={() => (step === 0 ? onBack() : setStep((s) => s - 1))}
        >
          Voltar
        </button>
        {step < STEPS.length - 1 ? (
          <button type="button" className="adm-btn" onClick={next}>
            <Check size={17} /> Continuar
          </button>
        ) : (
          <button
            type="button"
            className="adm-btn"
            disabled={!confirmed || finalConfirm}
            onClick={() => setFinalConfirm(true)}
          >
            <Send size={17} /> Enviar broadcast
          </button>
        )}
      </div>
      )}
    </section>
  );
}

function MediaPick({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className="flex size-14 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)] active:scale-95"
    >
      {children}
    </button>
  );
}
