import { useEffect, useRef, useState } from "react";
import { Check, FileText, Info, Package, Pencil, X } from "lucide-react";
import { updateDefaultCaption, updateNewPackCaption } from "../api/captions";
import type { ChannelDTO } from "../types.generated";
import { CaptionPreview } from "./CaptionPreview";
import { RichTextEditor } from "./RichTextEditor";

/* Aba Legendas: legenda padrão + New Pack do canal selecionado,
 * com editor rico e prévia portados da legacy. Reações, customizadas
 * e separador entram num passo seguinte. Salvar texto vazio continua
 * bloqueado, como na dashboard antiga (apagar não desativa). */

type Position = "above" | "below";

interface Feedback {
  kind: "success" | "error";
  text: string;
}

function positionOf(channel: ChannelDTO): Position {
  return channel.newPackMessagePosition === "below" ? "below" : "above";
}

export function LegendasTab({
  channel,
  loading,
  onChannelUpdated,
  onDirtyChange,
}: {
  channel: ChannelDTO;
  /** Detalhe do canal ainda carregando: edição bloqueada até chegar. */
  loading: boolean;
  onChannelUpdated: (channel: ChannelDTO) => void;
  onDirtyChange: (dirty: boolean) => void;
}) {
  const savedDefault = channel.defaultCaption?.caption ?? "";
  const savedNewPack = channel.newPackCaption ?? "";

  const [editingDefault, setEditingDefault] = useState(false);
  const [draftDefault, setDraftDefault] = useState(savedDefault);
  const [savingDefault, setSavingDefault] = useState(false);
  const [feedbackDefault, setFeedbackDefault] = useState<Feedback | null>(null);

  const [editingNewPack, setEditingNewPack] = useState(false);
  const [draftNewPack, setDraftNewPack] = useState(savedNewPack);
  const [messageButtons, setMessageButtons] = useState(channel.newPackMessageButtons);
  const [stickerButtons, setStickerButtons] = useState(channel.newPackStickerButtons);
  const [position, setPosition] = useState<Position>(positionOf(channel));
  const [replyToSticker, setReplyToSticker] = useState(channel.newPackReplyToSticker);
  const [savingNewPack, setSavingNewPack] = useState(false);
  const [feedbackNewPack, setFeedbackNewPack] = useState<Feedback | null>(null);
  const [showHelp, setShowHelp] = useState(false);

  const dirtyDefault = editingDefault && draftDefault !== savedDefault;
  const dirtyNewPack =
    editingNewPack &&
    (draftNewPack !== savedNewPack ||
      messageButtons !== channel.newPackMessageButtons ||
      stickerButtons !== channel.newPackStickerButtons ||
      position !== positionOf(channel) ||
      (position === "below" && replyToSticker !== channel.newPackReplyToSticker));
  const dirty = dirtyDefault || dirtyNewPack;

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange(false), [onDirtyChange]);

  // Detalhe do canal chegando depois (ou salvamento) atualiza os
  // rascunhos só de quem não está editando — nunca apaga digitação.
  const dirtyRef = useRef({ dirtyDefault, dirtyNewPack });
  dirtyRef.current = { dirtyDefault, dirtyNewPack };
  useEffect(() => {
    if (!dirtyRef.current.dirtyDefault) setDraftDefault(savedDefault);
  }, [savedDefault]);
  useEffect(() => {
    if (!dirtyRef.current.dirtyNewPack) {
      setDraftNewPack(savedNewPack);
      setMessageButtons(channel.newPackMessageButtons);
      setStickerButtons(channel.newPackStickerButtons);
      setPosition(positionOf(channel));
      setReplyToSticker(channel.newPackReplyToSticker);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    savedNewPack,
    channel.newPackMessageButtons,
    channel.newPackStickerButtons,
    channel.newPackMessagePosition,
    channel.newPackReplyToSticker,
  ]);

  // Confirmação de salvamento some sozinha; erro fica até agir.
  useEffect(() => {
    if (feedbackDefault?.kind !== "success") return;
    const t = setTimeout(() => setFeedbackDefault(null), 4000);
    return () => clearTimeout(t);
  }, [feedbackDefault]);
  useEffect(() => {
    if (feedbackNewPack?.kind !== "success") return;
    const t = setTimeout(() => setFeedbackNewPack(null), 4000);
    return () => clearTimeout(t);
  }, [feedbackNewPack]);

  const saveDefault = async () => {
    if (!draftDefault.trim() || savingDefault) return;
    setSavingDefault(true);
    setFeedbackDefault(null);
    try {
      await updateDefaultCaption(channel.id, draftDefault);
      onChannelUpdated({
        ...channel,
        defaultCaption: {
          captionId: channel.defaultCaption?.captionId ?? "",
          created_at: channel.defaultCaption?.created_at ?? "",
          messagePermission: channel.defaultCaption?.messagePermission,
          buttonsPermission: channel.defaultCaption?.buttonsPermission,
          caption: draftDefault,
        },
      });
      setEditingDefault(false);
      setFeedbackDefault({ kind: "success", text: "Legenda padrão salva." });
    } catch (err) {
      setFeedbackDefault({
        kind: "error",
        text: err instanceof Error ? err.message : "Erro ao salvar a legenda padrão.",
      });
    } finally {
      setSavingDefault(false);
    }
  };

  const cancelDefault = () => {
    setDraftDefault(savedDefault);
    setEditingDefault(false);
    setFeedbackDefault(null);
  };

  const saveNewPack = async () => {
    if (!draftNewPack.trim() || savingNewPack) return;
    const payload = {
      newPackCaption: draftNewPack,
      newPackMessageButtons: messageButtons,
      newPackStickerButtons: stickerButtons,
      newPackMessagePosition: position,
      newPackReplyToSticker: position === "below" && replyToSticker,
    };
    setSavingNewPack(true);
    setFeedbackNewPack(null);
    try {
      await updateNewPackCaption(channel.id, payload);
      onChannelUpdated({ ...channel, ...payload });
      setReplyToSticker(payload.newPackReplyToSticker);
      setEditingNewPack(false);
      setShowHelp(false);
      setFeedbackNewPack({ kind: "success", text: "New Pack salvo." });
    } catch (err) {
      setFeedbackNewPack({
        kind: "error",
        text: err instanceof Error ? err.message : "Erro ao salvar o New Pack.",
      });
    } finally {
      setSavingNewPack(false);
    }
  };

  const cancelNewPack = () => {
    setDraftNewPack(savedNewPack);
    setMessageButtons(channel.newPackMessageButtons);
    setStickerButtons(channel.newPackStickerButtons);
    setPosition(positionOf(channel));
    setReplyToSticker(channel.newPackReplyToSticker);
    setEditingNewPack(false);
    setShowHelp(false);
    setFeedbackNewPack(null);
  };

  const appendVariable = (variable: string) => {
    setDraftNewPack((prev) => (prev && !/\s$/.test(prev) ? `${prev} ${variable}` : prev + variable));
  };

  return (
    <section aria-label="Legendas" className="flex flex-col gap-2.5">
      <h2 className="text-lg font-black text-[var(--text)]">Legendas</h2>
      <p className="-mt-1.5 text-sm font-semibold text-[var(--dim)]">
        {channel.title || "Canal sem nome"}
      </p>

      {/* ── Legenda padrão ── */}
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
        <CardHeader
          icon={FileText}
          title="Legenda padrão"
          desc="Aplicada em todas as mensagens do canal"
          active={Boolean(savedDefault.trim())}
          editing={editingDefault}
          editDisabled={loading}
          onEdit={() => {
            setFeedbackDefault(null);
            setEditingDefault(true);
          }}
        />

        {feedbackDefault && <FeedbackBanner feedback={feedbackDefault} />}

        {editingDefault ? (
          <div className="mt-4 flex flex-col gap-3">
            <RichTextEditor
              value={draftDefault}
              onChange={setDraftDefault}
              rows={5}
              placeholder="Legenda padrão…"
              ariaLabel="Texto da legenda padrão"
            />
            <LivePreview text={draftDefault} />
            {!draftDefault.trim() && (
              <p className="text-sm font-semibold text-[var(--dim)]">
                O texto não pode ficar vazio para salvar.
              </p>
            )}
            <SaveActions
              saving={savingDefault}
              canSave={Boolean(draftDefault.trim())}
              onCancel={cancelDefault}
              onSave={() => void saveDefault()}
            />
          </div>
        ) : (
          <button
            type="button"
            disabled={loading}
            onClick={() => {
              setFeedbackDefault(null);
              setEditingDefault(true);
            }}
            aria-label="Editar legenda padrão"
            className="mt-4 block w-full rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5 text-left active:scale-[0.99]"
          >
            <CaptionPreview text={savedDefault} />
          </button>
        )}
      </div>

      {/* ── New Pack ── */}
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
        <CardHeader
          icon={Package}
          title="New Pack"
          desc="Mensagem enviada quando um pack novo é detectado"
          active={Boolean(savedNewPack.trim())}
          editing={editingNewPack}
          editDisabled={loading}
          onEdit={() => {
            setFeedbackNewPack(null);
            setEditingNewPack(true);
          }}
        />

        {feedbackNewPack && <FeedbackBanner feedback={feedbackNewPack} />}

        {editingNewPack ? (
          <div className="mt-4 flex flex-col gap-3">
            <RichTextEditor
              value={draftNewPack}
              onChange={setDraftNewPack}
              rows={6}
              placeholder="Template do New Pack…"
              ariaLabel="Texto do New Pack"
            />
            <LivePreview text={draftNewPack} />

            <div className="flex flex-col gap-2">
              <ToggleRow
                label="Botão na mensagem do bot"
                desc="Mostra o botão do pack na mensagem editada."
                checked={messageButtons}
                onChange={setMessageButtons}
              />
              <ToggleRow
                label="Botão no sticker do pack"
                desc="Mostra o botão abaixo do sticker enviado."
                checked={stickerButtons}
                onChange={setStickerButtons}
              />
              <div className="grid grid-cols-2 gap-2" role="group" aria-label="Posição da mensagem">
                {(
                  [
                    { id: "above", label: "Mensagem acima" },
                    { id: "below", label: "Mensagem abaixo" },
                  ] as { id: Position; label: string }[]
                ).map((option) => (
                  <button
                    key={option.id}
                    type="button"
                    aria-pressed={position === option.id}
                    onClick={() => setPosition(option.id)}
                    className={`min-h-[52px] rounded-full px-3 font-extrabold ${
                      position === option.id
                        ? "bg-[var(--accent)] text-[var(--on-accent)]"
                        : "bg-[var(--surface-soft)] text-[var(--text)]"
                    }`}
                  >
                    {option.label}
                  </button>
                ))}
              </div>
              {position === "below" && (
                <ToggleRow
                  label="Marcar sticker"
                  desc="Envia a mensagem respondendo ao sticker do pack."
                  checked={replyToSticker}
                  onChange={setReplyToSticker}
                />
              )}
            </div>

            <div>
              <button
                type="button"
                aria-expanded={showHelp}
                onClick={() => setShowHelp((v) => !v)}
                className="flex min-h-[44px] items-center gap-1.5 font-extrabold text-[var(--accent)]"
              >
                <Info size={17} /> Variáveis disponíveis
              </button>
              {showHelp && (
                <div className="rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5">
                  <p className="text-sm font-semibold leading-relaxed text-[var(--dim)]">
                    Toque numa variável para inserir no texto. Ex.:{" "}
                    <span className="font-mono font-bold text-[var(--text)]">[abrir pack]($link)</span>
                  </p>
                  <div className="mt-2.5 flex flex-wrap gap-1.5">
                    {["$name", "$title", "$link", "$count"].map((variable) => (
                      <button
                        key={variable}
                        type="button"
                        onClick={() => appendVariable(variable)}
                        className="min-h-[40px] rounded-full bg-[var(--surface)] px-3.5 font-mono text-sm font-bold text-[var(--accent)] shadow-sm active:scale-95"
                      >
                        {variable}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {!draftNewPack.trim() && (
              <p className="text-sm font-semibold text-[var(--dim)]">
                O texto não pode ficar vazio para salvar.
              </p>
            )}
            <SaveActions
              saving={savingNewPack}
              canSave={Boolean(draftNewPack.trim())}
              onCancel={cancelNewPack}
              onSave={() => void saveNewPack()}
            />
          </div>
        ) : (
          <>
            <button
              type="button"
              disabled={loading}
              onClick={() => {
                setFeedbackNewPack(null);
                setEditingNewPack(true);
              }}
              aria-label="Editar New Pack"
              className="mt-4 block w-full rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5 text-left active:scale-[0.99]"
            >
              <CaptionPreview text={savedNewPack} emptyText="Toque para adicionar o New Pack…" />
            </button>
            <div className="mt-3 flex flex-wrap gap-1.5">
              <SummaryChip>{positionOf(channel) === "below" ? "Mensagem abaixo" : "Mensagem acima"}</SummaryChip>
              <SummaryChip>{channel.newPackMessageButtons ? "Botão na mensagem" : "Sem botão na mensagem"}</SummaryChip>
              <SummaryChip>{channel.newPackStickerButtons ? "Botão no sticker" : "Sem botão no sticker"}</SummaryChip>
              {positionOf(channel) === "below" && channel.newPackReplyToSticker && (
                <SummaryChip>Marca o sticker</SummaryChip>
              )}
            </div>
          </>
        )}
      </div>
    </section>
  );
}

function CardHeader({
  icon: Icon,
  title,
  desc,
  active,
  editing,
  editDisabled,
  onEdit,
}: {
  icon: typeof FileText;
  title: string;
  desc: string;
  active: boolean;
  editing: boolean;
  editDisabled: boolean;
  onEdit: () => void;
}) {
  return (
    <div className="flex items-center gap-3.5">
      <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
        <Icon size={22} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex flex-wrap items-center gap-2">
          <span className="font-extrabold text-[var(--text)]">{title}</span>
          <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--accent)]">
            {active ? "Ativa" : "Desativada"}
          </span>
        </span>
        <span className="block text-sm font-semibold text-[var(--dim)]">{desc}</span>
      </span>
      {!editing && (
        <button
          type="button"
          disabled={editDisabled}
          onClick={onEdit}
          className="flex min-h-[44px] shrink-0 items-center gap-1.5 rounded-full bg-[var(--surface-soft)] px-4 font-extrabold text-[var(--accent)] active:scale-95 disabled:opacity-50"
        >
          <Pencil size={15} /> Editar
        </button>
      )}
    </div>
  );
}

function FeedbackBanner({ feedback }: { feedback: Feedback }) {
  const success = feedback.kind === "success";
  return (
    <p
      role={success ? "status" : "alert"}
      className="mt-4 flex items-center gap-2 rounded-2xl px-4 py-3 text-sm font-bold"
      style={{
        background: success ? "var(--success-bg)" : "var(--error-bg)",
        color: success ? "var(--success-text)" : "var(--error-text)",
      }}
    >
      {success ? <Check size={17} className="shrink-0" /> : <X size={17} className="shrink-0" />}
      {feedback.text}
    </p>
  );
}

function LivePreview({ text }: { text: string }) {
  return (
    <div>
      <p className="mb-1.5 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">Prévia</p>
      <div className="rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5">
        <CaptionPreview text={text} emptyText="A prévia aparece aqui conforme você digita." />
      </div>
    </div>
  );
}

function SaveActions({
  saving,
  canSave,
  onCancel,
  onSave,
}: {
  saving: boolean;
  canSave: boolean;
  onCancel: () => void;
  onSave: () => void;
}) {
  return (
    <div className="grid grid-cols-2 gap-2">
      <button
        type="button"
        disabled={saving}
        onClick={onCancel}
        className="flex min-h-[52px] items-center justify-center gap-1.5 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
      >
        <X size={17} /> Cancelar
      </button>
      <button
        type="button"
        disabled={saving || !canSave}
        onClick={onSave}
        className="flex min-h-[52px] items-center justify-center gap-1.5 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] disabled:opacity-50"
      >
        <Check size={17} /> {saving ? "Salvando…" : "Salvar"}
      </button>
    </div>
  );
}

function ToggleRow({
  label,
  desc,
  checked,
  onChange,
}: {
  label: string;
  desc: string;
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
      className="flex w-full items-center gap-3 rounded-[18px] bg-[var(--surface-soft)] px-4 py-3.5 text-left"
    >
      <span className="min-w-0 flex-1">
        <span className="block font-extrabold text-[var(--text)]">{label}</span>
        <span className="block text-sm font-semibold text-[var(--dim)]">{desc}</span>
      </span>
      <span
        aria-hidden
        className={`relative h-8 w-[52px] shrink-0 rounded-full transition-colors ${
          checked ? "bg-[var(--accent)]" : "bg-[var(--border)]"
        }`}
      >
        <span
          className={`absolute top-1 h-6 w-6 rounded-full bg-white shadow transition-all ${
            checked ? "left-[24px]" : "left-1"
          }`}
        />
      </span>
    </button>
  );
}

function SummaryChip({ children }: { children: React.ReactNode }) {
  return (
    <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--dim)]">
      {children}
    </span>
  );
}
