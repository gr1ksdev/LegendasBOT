import { useEffect, useRef, useState } from "react";
import { Check, FileText, Info, Package, Pencil, X } from "lucide-react";
import { updateDefaultCaption, updateNewPackCaption } from "../api/captions";
import type { ChannelDTO } from "../types.generated";
import { BottomSheet } from "./BottomSheet";
import { CaptionPreview } from "./CaptionPreview";
import { ReactionsCards } from "./ReactionsCards";
import { RichTextEditor } from "./RichTextEditor";
import { toast } from "./Toast";

/* Aba Legendas: legenda padrão + New Pack do canal selecionado.
 * Os cards só mostram a prévia salva; editar abre uma janela igual
 * à do botão "+" (bottom sheet 80%), com editor rico e
 * Cancelar/Salvar fixos embaixo. Fechar a janela sem salvar
 * preserva o rascunho (o card avisa); Cancelar descarta.
 * Depois vêm Reações/Vote e, após o divisor "OUTRAS OPÇÕES",
 * as reações nativas (ReactionsCards), como na antiga.
 * Customizadas e separador entram num passo seguinte.
 * Salvar texto vazio continua bloqueado, como na dashboard antiga
 * (apagar não desativa). */

type Position = "above" | "below";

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

  const [sheetDefaultOpen, setSheetDefaultOpen] = useState(false);
  const [draftDefault, setDraftDefault] = useState(savedDefault);
  const [savingDefault, setSavingDefault] = useState(false);

  const [sheetNewPackOpen, setSheetNewPackOpen] = useState(false);
  const [draftNewPack, setDraftNewPack] = useState(savedNewPack);
  const [messageButtons, setMessageButtons] = useState(channel.newPackMessageButtons);
  const [stickerButtons, setStickerButtons] = useState(channel.newPackStickerButtons);
  const [position, setPosition] = useState<Position>(positionOf(channel));
  const [replyToSticker, setReplyToSticker] = useState(channel.newPackReplyToSticker);
  const [savingNewPack, setSavingNewPack] = useState(false);
  const [showHelp, setShowHelp] = useState(false);
  const [voteDirty, setVoteDirty] = useState(false);

  // Rascunho conta como alteração mesmo com a janela fechada:
  // fechar preserva, sair do canal pede confirmação.
  const dirtyDefault = draftDefault !== savedDefault;
  const dirtyNewPack =
    draftNewPack !== savedNewPack ||
    messageButtons !== channel.newPackMessageButtons ||
    stickerButtons !== channel.newPackStickerButtons ||
    position !== positionOf(channel) ||
    (position === "below" && replyToSticker !== channel.newPackReplyToSticker);
  const dirty = dirtyDefault || dirtyNewPack || voteDirty;

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange(false), [onDirtyChange]);

  // Detalhe do canal chegando depois (a aba monta com o canal da
  // lista, ainda sem a legenda; o detalhe vem em seguida) atualiza
  // o rascunho só se ele ainda estiver igual ao valor salvo
  // anterior — ou seja, sem digitação do usuário. Comparar com o
  // salvo NOVO marcaria o rascunho vazio como "alterado" e ele
  // nunca receberia a legenda real (bug do editor abrindo vazio).
  const prevSavedDefaultRef = useRef(savedDefault);
  useEffect(() => {
    const prevSaved = prevSavedDefaultRef.current;
    prevSavedDefaultRef.current = savedDefault;
    setDraftDefault((draft) => (draft === prevSaved ? savedDefault : draft));
  }, [savedDefault]);

  const prevSavedNewPackRef = useRef({
    caption: savedNewPack,
    messageButtons: channel.newPackMessageButtons,
    stickerButtons: channel.newPackStickerButtons,
    position: positionOf(channel),
    replyToSticker: channel.newPackReplyToSticker,
  });
  useEffect(() => {
    const prev = prevSavedNewPackRef.current;
    const next = {
      caption: savedNewPack,
      messageButtons: channel.newPackMessageButtons,
      stickerButtons: channel.newPackStickerButtons,
      position: positionOf(channel),
      replyToSticker: channel.newPackReplyToSticker,
    };
    prevSavedNewPackRef.current = next;
    setDraftNewPack((draft) => (draft === prev.caption ? next.caption : draft));
    setMessageButtons((v) => (v === prev.messageButtons ? next.messageButtons : v));
    setStickerButtons((v) => (v === prev.stickerButtons ? next.stickerButtons : v));
    setPosition((v) => (v === prev.position ? next.position : v));
    setReplyToSticker((v) => (v === prev.replyToSticker ? next.replyToSticker : v));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    savedNewPack,
    channel.newPackMessageButtons,
    channel.newPackStickerButtons,
    channel.newPackMessagePosition,
    channel.newPackReplyToSticker,
  ]);

  const saveDefault = async () => {
    if (!draftDefault.trim() || savingDefault) return;
    setSavingDefault(true);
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
      setSheetDefaultOpen(false);
      toast.success("Legenda padrão salva.");
    } catch (err) {
      // A janela continua aberta com o texto digitado; o erro vai de toast.
      toast.error(err instanceof Error ? err.message : "Erro ao salvar a legenda padrão.");
    } finally {
      setSavingDefault(false);
    }
  };

  const cancelDefault = () => {
    setDraftDefault(savedDefault);
    setSheetDefaultOpen(false);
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
    try {
      await updateNewPackCaption(channel.id, payload);
      onChannelUpdated({ ...channel, ...payload });
      setReplyToSticker(payload.newPackReplyToSticker);
      setSheetNewPackOpen(false);
      setShowHelp(false);
      toast.success("New Pack salvo.");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao salvar o New Pack.");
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
    setSheetNewPackOpen(false);
    setShowHelp(false);
  };

  const appendVariable = (variable: string) => {
    setDraftNewPack((prev) => (prev && !/\s$/.test(prev) ? `${prev} ${variable}` : prev + variable));
  };

  return (
    <section aria-label="Legendas" className="flex flex-col">
      <div className="mb-7">
        <h2 className="text-lg font-black text-[var(--text)]">Legendas</h2>
        <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          {channel.title || "Canal sem nome"}
        </p>
      </div>

      <div className="flex flex-col gap-7">
        {/* ── Legenda padrão ── */}
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-6 shadow-sm">
          <CardHeader
            icon={FileText}
            title="Legenda padrão"
            active={Boolean(savedDefault.trim())}
            dirty={dirtyDefault}
            editDisabled={loading}
            onEdit={() => setSheetDefaultOpen(true)}
          />

          <button
            type="button"
            disabled={loading}
            onClick={() => setSheetDefaultOpen(true)}
            aria-label="Editar legenda padrão"
            aria-haspopup="dialog"
            className="mt-6 block w-full rounded-[18px] bg-[var(--surface-soft)] px-5 py-5 text-left leading-relaxed active:scale-[0.99]"
          >
            <CaptionPreview text={savedDefault} />
          </button>
        </div>

        {/* ── New Pack ── */}
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-6 shadow-sm">
          <CardHeader
            icon={Package}
            title="New Pack"
            active={Boolean(savedNewPack.trim())}
            dirty={dirtyNewPack}
            editDisabled={loading}
            onEdit={() => setSheetNewPackOpen(true)}
          />

          <button
            type="button"
            disabled={loading}
            onClick={() => setSheetNewPackOpen(true)}
            aria-label="Editar New Pack"
            aria-haspopup="dialog"
            className="mt-6 block w-full rounded-[18px] bg-[var(--surface-soft)] px-5 py-5 text-left leading-relaxed active:scale-[0.99]"
          >
            <CaptionPreview text={savedNewPack} emptyText="Toque para adicionar o New Pack…" />
          </button>

          <div className="mt-5 flex flex-wrap gap-2">
            <SummaryChip>{positionOf(channel) === "below" ? "Mensagem abaixo" : "Mensagem acima"}</SummaryChip>
            <SummaryChip>{channel.newPackMessageButtons ? "Botão na mensagem" : "Sem botão na mensagem"}</SummaryChip>
            <SummaryChip>{channel.newPackStickerButtons ? "Botão no sticker" : "Sem botão no sticker"}</SummaryChip>
            {positionOf(channel) === "below" && channel.newPackReplyToSticker && (
              <SummaryChip>Marca o sticker</SummaryChip>
            )}
          </div>
        </div>

        {/* ── Reações/Vote + nativas ── */}
        <ReactionsCards
          channel={channel}
          loading={loading}
          onChannelUpdated={onChannelUpdated}
          onVoteDirtyChange={setVoteDirty}
        />
      </div>

      {/* ── Janela de edição: legenda padrão ── */}
      {sheetDefaultOpen && (
        <BottomSheet
          ariaLabel="Editar legenda padrão"
          title="Legenda padrão"
          subtitle="Aplicada em todas as mensagens do canal"
          onClose={() => setSheetDefaultOpen(false)}
          footer={
            <SaveActions
              saving={savingDefault}
              canSave={Boolean(draftDefault.trim())}
              onCancel={cancelDefault}
              onSave={() => void saveDefault()}
            />
          }
        >
          <div className="flex flex-col gap-7">
            <div>
              <SectionLabel>Texto</SectionLabel>
              <RichTextEditor
                value={draftDefault}
                onChange={setDraftDefault}
                rows={14}
                placeholder="Legenda padrão…"
                ariaLabel="Texto da legenda padrão"
              />
              {!draftDefault.trim() && (
                <p className="mt-3 text-sm font-semibold leading-relaxed text-[var(--dim)]">
                  O texto não pode ficar vazio para salvar.
                </p>
              )}
            </div>

          </div>
        </BottomSheet>
      )}

      {/* ── Janela de edição: New Pack ── */}
      {sheetNewPackOpen && (
        <BottomSheet
          ariaLabel="Editar New Pack"
          title="New Pack"
          subtitle="Mensagem enviada quando um pack novo é detectado"
          onClose={() => setSheetNewPackOpen(false)}
          footer={
            <SaveActions
              saving={savingNewPack}
              canSave={Boolean(draftNewPack.trim())}
              onCancel={cancelNewPack}
              onSave={() => void saveNewPack()}
            />
          }
        >
          <div className="flex flex-col gap-7">
            <div>
              <SectionLabel>Texto</SectionLabel>
              <RichTextEditor
                value={draftNewPack}
                onChange={setDraftNewPack}
                rows={14}
                placeholder="Template do New Pack…"
                ariaLabel="Texto do New Pack"
              />
              {!draftNewPack.trim() && (
                <p className="mt-3 text-sm font-semibold leading-relaxed text-[var(--dim)]">
                  O texto não pode ficar vazio para salvar.
                </p>
              )}
            </div>

            <div>
              <SectionLabel>Botões e posição</SectionLabel>
              <div className="flex flex-col gap-3">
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
                <div className="grid grid-cols-2 gap-3" role="group" aria-label="Posição da mensagem">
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
                      className={`min-h-[56px] rounded-full px-4 font-extrabold leading-snug ${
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
            </div>

            <div>
              <button
                type="button"
                aria-expanded={showHelp}
                onClick={() => setShowHelp((v) => !v)}
                className="flex min-h-[48px] items-center gap-2 font-extrabold text-[var(--accent)]"
              >
                <Info size={18} /> Variáveis disponíveis
              </button>
              {showHelp && (
                <div className="mt-2 rounded-[18px] bg-[var(--surface-soft)] px-5 py-5">
                  <p className="text-sm font-semibold leading-relaxed text-[var(--dim)]">
                    Toque numa variável para inserir no texto. Ex.:{" "}
                    <span className="font-mono font-bold text-[var(--text)]">[abrir pack]($link)</span>
                  </p>
                  <div className="mt-4 flex flex-wrap gap-2">
                    {["$name", "$title", "$link", "$count"].map((variable) => (
                      <button
                        key={variable}
                        type="button"
                        onClick={() => appendVariable(variable)}
                        className="min-h-[44px] rounded-full bg-[var(--surface)] px-4 font-mono text-sm font-bold text-[var(--accent)] shadow-sm active:scale-95"
                      >
                        {variable}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>

          </div>
        </BottomSheet>
      )}
    </section>
  );
}

function CardHeader({
  icon: Icon,
  title,
  active,
  dirty,
  editDisabled,
  onEdit,
}: {
  icon: typeof FileText;
  title: string;
  active: boolean;
  dirty: boolean;
  editDisabled: boolean;
  onEdit: () => void;
}) {
  return (
    <div>
      <div className="flex items-center gap-4">
        <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
          <Icon size={22} />
        </span>
        <span className="min-w-0 flex-1 truncate font-extrabold leading-snug text-[var(--text)]">
          {title}
        </span>
        <button
          type="button"
          disabled={editDisabled}
          onClick={onEdit}
          aria-haspopup="dialog"
          className="flex min-h-[48px] shrink-0 items-center gap-1.5 rounded-full bg-[var(--surface-soft)] px-4 font-extrabold text-[var(--accent)] active:scale-95 disabled:opacity-50"
        >
          <Pencil size={15} /> Editar
        </button>
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-2">
        <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--accent)]">
          {active ? "Ativa" : "Desativada"}
        </span>
        {dirty && (
          <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--dim)]">
            Alterações não salvas
          </span>
        )}
      </div>
    </div>
  );
}

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">{children}</p>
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
    <div className="grid grid-cols-2 gap-3">
      <button
        type="button"
        disabled={saving}
        onClick={onCancel}
        className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
      >
        <X size={17} /> Cancelar
      </button>
      <button
        type="button"
        disabled={saving || !canSave}
        onClick={onSave}
        className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] disabled:opacity-50"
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
      className="flex w-full items-center gap-4 rounded-[18px] bg-[var(--surface-soft)] px-5 py-5 text-left"
    >
      <span className="min-w-0 flex-1">
        <span className="block font-extrabold leading-snug text-[var(--text)]">{label}</span>
        <span className="mt-1 block text-sm font-semibold leading-relaxed text-[var(--dim)]">{desc}</span>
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
    <span className="rounded-full bg-[var(--surface-soft)] px-3.5 py-1.5 text-xs font-extrabold text-[var(--dim)]">
      {children}
    </span>
  );
}
