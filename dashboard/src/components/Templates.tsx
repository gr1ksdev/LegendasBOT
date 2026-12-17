import { useCallback, useEffect, useRef, useState } from "react";
import { Check, ChevronLeft, ChevronRight, Copy, Plus, Trash2, X } from "lucide-react";
import {
  createTemplate,
  createTemplateButton,
  deleteTemplate,
  deleteTemplateButton,
  fetchTemplates,
  updateTemplate,
  updateTemplateButton,
  updateTemplateLayout,
} from "../api/templates";
import type { ChannelDTO, UserCaptionTemplate } from "../types.generated";
import {
  destinationState,
  displayDestination,
  normalizeDestination,
} from "../lib/buttonDestination";
import { BottomSheet } from "./BottomSheet";
import {
  ButtonFormView,
  ButtonGrid,
  DimensionControl,
  MAX_COLS,
  MAX_ROWS,
  neededCols,
  neededRows,
  styleOf,
  type ButtonForm,
  type DraftButton,
} from "./BotoesTab";
import { RichTextEditor } from "./RichTextEditor";
import { TelegramPreview, type PreviewButton } from "./TelegramPreview";
import { toast } from "./Toast";

/* Meus Templates, fiel ao mock aprovado: linha compacta na home
 * acima de "Meus canais", página própria e janela de edição 80%
 * reaproveitando o editor rico, a grade de botões do canal e a
 * mini-tela do Telegram (bolha vazia de uma linha + legenda +
 * botões). O template é do usuário: escrever !codigo no início
 * do post substitui legenda e botões de qualquer canal. */

const MAX_TEMPLATES = 100;
const MAX_CAPTION = 4096;
const CODE_RE = /^[A-Za-z0-9_]{1,64}$/;

function excerpt(caption: string): string {
  return (caption || "").replace(/[*_`~>]/g, "").replace(/\s+/g, " ").trim();
}

/** Linha compacta da home, logo abaixo da saudação e acima da
 * lista de canais — visível sem rolar mesmo com muitos canais. */
export function TemplatesEntryCard({ onOpen }: { onOpen: () => void }) {
  const [count, setCount] = useState<number | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    fetchTemplates(controller.signal)
      .then((list) => setCount(list.length))
      .catch(() => {
        // Contagem é complementar: mantém "…" se a API falhar.
      });
    return () => controller.abort();
  }, []);
  return (
    <button
      type="button"
      onClick={onOpen}
      aria-label="Meus Templates"
      className="tpl-entry flex w-full items-center gap-2.5 rounded-[var(--radius)] bg-[var(--surface)] text-left shadow-sm active:scale-[0.99]"
    >
      <span className="tpl-entry-icon flex shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
        <Copy size={20} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-extrabold leading-snug text-[var(--text)]">
          Meus Templates
        </span>
        <span className="block truncate text-sm font-semibold leading-snug text-[var(--dim)]">
          {count === null ? "…" : count === 1 ? "1 template" : `${count} templates`}
        </span>
      </span>
      <span className="shrink-0 rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--dim)]">
        !codigo
      </span>
      <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
    </button>
  );
}

export function TemplatesPage({ onBack }: { onBack: () => void }) {
  const [items, setItems] = useState<UserCaptionTemplate[] | null>(null);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<UserCaptionTemplate | "new" | null>(null);

  const load = useCallback(async () => {
    setError("");
    try {
      setItems(await fetchTemplates());
    } catch (err) {
      setError(err instanceof Error ? err.message : "Erro ao carregar os templates.");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const atLimit = items !== null && items.length >= MAX_TEMPLATES;
  const newButton = (
    <button
      type="button"
      disabled={atLimit}
      onClick={() => setEditing("new")}
      className="ag-btn-accent"
    >
      <Plus size={19} /> Novo template
    </button>
  );

  return (
    <section aria-label="Meus Templates" className="flex flex-col gap-2.5">
      <button type="button" onClick={onBack} className="ag-back">
        <ChevronLeft size={20} /> Início
      </button>
      <div className="ag-head">
        <div>
          <h2 className="text-lg font-black text-[var(--text)]">Meus Templates</h2>
          <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            Crie e gerencie seus templates de legendas e botões.
          </p>
        </div>
        {items && items.length > 0 && (
          <span className="ag-count">
            {items.length} de {MAX_TEMPLATES}
          </span>
        )}
      </div>

      {error && (
        <div className="rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-sm">
          <p role="alert" className="font-extrabold text-[var(--error-text)]">
            Não foi possível carregar seus templates.
          </p>
          <p className="mt-1 text-sm font-semibold text-[var(--dim)]">{error}</p>
          <button
            type="button"
            onClick={() => void load()}
            className="mt-4 min-h-[48px] rounded-full bg-[var(--accent)] px-6 font-extrabold text-[var(--on-accent)]"
          >
            Tentar de novo
          </button>
        </div>
      )}

      {items === null && !error &&
        [0, 1, 2].map((n) => (
          <div
            key={n}
            className="h-[92px] animate-pulse rounded-[var(--radius)] bg-[var(--surface)] shadow-sm"
          />
        ))}

      {items && items.length === 0 && (
        <div className="ag-empty">
          <span className="ag-empty-icon" aria-hidden>
            <Copy size={26} />
          </span>
          <p className="ag-empty-title">Nenhum template ainda</p>
          <p className="ag-empty-text">
            Escreva !codigo no início de um post e o template substitui a legenda e os
            botões do canal. Exemplo: comece o post com !promo e a legenda e os botões
            salvos aqui entram no lugar.
          </p>
          {newButton}
        </div>
      )}

      {items && items.length > 0 && (
        <>
          {newButton}
          {atLimit && (
            <p className="text-center text-sm font-semibold text-[var(--dim)]">
              Limite de {MAX_TEMPLATES} templates atingido. Exclua um para criar outro.
            </p>
          )}
          {items.map((template) => {
            const text = excerpt(template.caption);
            const btnCount = template.buttons?.length ?? 0;
            return (
              <button
                key={template.id}
                type="button"
                onClick={() => setEditing(template)}
                aria-label={`Editar template !${template.code}`}
                className="w-full rounded-[var(--radius)] bg-[var(--surface)] p-4 text-left shadow-sm active:scale-[0.99]"
              >
                <span className="flex items-center gap-3">
                  <span className="min-w-0 flex-1 truncate text-base font-black text-[var(--accent)]">
                    !{template.code}
                  </span>
                  <ChevronRight size={20} className="shrink-0 text-[var(--dim)]" />
                </span>
                {text && <span className="tpl-excerpt">{text}</span>}
                <span className="mt-3 flex flex-wrap gap-1.5">
                  <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--dim)]">
                    {btnCount === 0 ? "Sem botões" : btnCount === 1 ? "1 botão" : `${btnCount} botões`}
                  </span>
                  {!text && (
                    <span className="rounded-full bg-[var(--surface-soft)] px-2.5 py-1 text-xs font-extrabold text-[var(--dim)]">
                      Sem legenda
                    </span>
                  )}
                </span>
              </button>
            );
          })}
          <p className="rounded-[18px] bg-[var(--surface-soft)] px-5 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
            Para usar, escreva !codigo no início do post em qualquer canal — o prefixo
            some e a legenda e os botões do template substituem os do canal.
          </p>
        </>
      )}

      {editing && (
        <TemplateEditSheet
          template={editing === "new" ? null : editing}
          existing={items ?? []}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            void load();
          }}
          onDeleted={() => {
            setEditing(null);
            void load();
          }}
        />
      )}
    </section>
  );
}

const PREVIEW_CHANNEL = { id: 0, title: "Seu canal", inviteUrl: "" } as ChannelDTO;

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">
      {children}
    </p>
  );
}

function TemplateEditSheet({
  template,
  existing,
  onClose,
  onSaved,
  onDeleted,
}: {
  template: UserCaptionTemplate | null;
  existing: UserCaptionTemplate[];
  onClose: () => void;
  onSaved: () => void;
  onDeleted: () => void;
}) {
  const isNew = !template;
  const [code, setCode] = useState(template ? template.code : "");
  const [caption, setCaption] = useState(template ? template.caption : "");
  const [buttons, setButtons] = useState<DraftButton[]>(() =>
    template ? (template.buttons ?? []).map((b) => ({ ...b })) : [],
  );
  const [deletedIds, setDeletedIds] = useState<string[]>([]);
  const [cols, setCols] = useState(() => neededCols(template?.buttons ?? []));
  const [rows, setRows] = useState(() => neededRows(template?.buttons ?? []));
  const [form, setForm] = useState<ButtonForm | null>(null);
  const [formError, setFormError] = useState("");
  const [confirmBtnDelete, setConfirmBtnDelete] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);
  // Id real depois de criar: se algo falhar no meio do salvamento,
  // a nova tentativa atualiza o mesmo template em vez de duplicar.
  const [createdId, setCreatedId] = useState<string | null>(null);
  const templateId = template?.id ?? createdId;
  // Botões como estão no servidor, para só atualizar os que mudaram
  // (e não perder edição feita depois de uma falha parcial).
  const baselineRef = useRef(
    new Map<string, DraftButton>(
      (template?.buttons ?? []).map((b) => [b.buttonId, { ...b }]),
    ),
  );

  const cleanCode = code.trim();
  const codeValid = CODE_RE.test(cleanCode);
  const dup =
    cleanCode.length > 0 &&
    existing.some(
      (t) =>
        t.code.toLowerCase() === cleanCode.toLowerCase() &&
        t.id !== template?.id &&
        t.id !== createdId,
    );
  const codeError = dup || (cleanCode.length > 0 && !codeValid);
  const captionOver = caption.length > MAX_CAPTION;
  const canSave =
    codeValid &&
    !dup &&
    !captionOver &&
    (caption.trim().length > 0 || buttons.length > 0) &&
    !saving &&
    !deleting;

  const changeCols = (next: number) => {
    if (next < 1 || next > Math.max(MAX_COLS, cols)) return;
    const outside = buttons.filter((b) => b.positionX >= next);
    if (outside.length > 0) {
      toast.warning(
        `Não dá para reduzir: ${outside.map((b) => `"${b.nameButton}"`).join(", ")} ficaria fora da grade. Mova ou exclua antes.`,
      );
      return;
    }
    setCols(next);
  };

  const changeRows = (next: number) => {
    if (next < 1 || next > Math.max(MAX_ROWS, rows)) return;
    const outside = buttons.filter((b) => b.positionY >= next);
    if (outside.length > 0) {
      toast.warning(
        `Não dá para reduzir: ${outside.map((b) => `"${b.nameButton}"`).join(", ")} ficaria fora da grade. Mova ou exclua antes.`,
      );
      return;
    }
    setRows(next);
  };

  const moveButton = (id: string, x: number, y: number) => {
    setButtons((current) => {
      const moving = current.find((b) => b.buttonId === id);
      if (!moving || (moving.positionX === x && moving.positionY === y)) return current;
      return current.map((b) => {
        if (b.buttonId === id) return { ...b, positionX: x, positionY: y };
        if (b.positionX === x && b.positionY === y) {
          return { ...b, positionX: moving.positionX, positionY: moving.positionY };
        }
        return b;
      });
    });
  };

  const openAdd = (x: number, y: number) => {
    setFormError("");
    setConfirmBtnDelete(false);
    setForm({ id: null, x, y, name: "", url: "", style: "" });
  };

  const openEdit = (button: DraftButton) => {
    setFormError("");
    setConfirmBtnDelete(false);
    setForm({
      id: button.buttonId,
      x: button.positionX,
      y: button.positionY,
      name: button.nameButton,
      url: displayDestination(button.buttonUrl),
      style: styleOf(button),
    });
  };

  const submitForm = () => {
    if (!form) return;
    const name = form.name.trim();
    if (!name) {
      setFormError("O nome do botão é obrigatório.");
      return;
    }
    const url = normalizeDestination(form.url);
    if (!url) return; // inválido: só a caixa vermelha, sem texto de erro
    if (form.id === null) {
      const tempId = `new-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
      setButtons((current) => [
        ...current,
        {
          buttonId: tempId,
          nameButton: name,
          buttonUrl: url,
          style: form.style,
          positionX: form.x,
          positionY: form.y,
          isNew: true,
        },
      ]);
    } else {
      setButtons((current) =>
        current.map((b) =>
          b.buttonId === form.id
            ? { ...b, nameButton: name, buttonUrl: url, style: form.style }
            : b,
        ),
      );
    }
    setForm(null);
  };

  const deleteFromForm = () => {
    if (!form?.id) return;
    const target = buttons.find((b) => b.buttonId === form.id);
    setButtons((current) => current.filter((b) => b.buttonId !== form.id));
    if (target && !target.isNew) {
      setDeletedIds((current) => [...current, target.buttonId]);
    }
    setForm(null);
    setConfirmBtnDelete(false);
  };

  const save = async () => {
    if (!canSave) return;
    setSaving(true);
    let working = [...buttons];
    let pendingDeletes = [...deletedIds];
    try {
      // 1) Template (cria ou atualiza código/legenda). reactions é
      // campo morto: preserva o valor salvo, sem expor na tela.
      let id = templateId;
      if (!id) {
        const created = await createTemplate({ code: cleanCode, caption });
        id = created.id;
        setCreatedId(id);
      } else {
        await updateTemplate(id, {
          code: cleanCode,
          caption,
          reactions: template?.reactions ?? "",
        });
      }
      // 2) Excluir botões removidos (libera o limite do template).
      for (const buttonId of pendingDeletes) {
        await deleteTemplateButton(id, buttonId);
        baselineRef.current.delete(buttonId);
        pendingDeletes = pendingDeletes.filter((d) => d !== buttonId);
        setDeletedIds(pendingDeletes);
      }
      // 3) Criar os novos, trocando o id temporário pelo real.
      for (const button of working.filter((b) => b.isNew)) {
        const created = await createTemplateButton(id, {
          nameButton: button.nameButton,
          buttonUrl: button.buttonUrl,
          style: styleOf(button),
        });
        baselineRef.current.set(created.buttonId, { ...button, buttonId: created.buttonId });
        working = working.map((b) =>
          b.buttonId === button.buttonId
            ? { ...b, buttonId: created.buttonId, isNew: false }
            : b,
        );
        setButtons(working);
      }
      // 4) Atualizar nome/URL/cor dos existentes que mudaram.
      for (const button of working) {
        const before = baselineRef.current.get(button.buttonId);
        if (!before) continue;
        if (
          before.nameButton !== button.nameButton ||
          before.buttonUrl !== button.buttonUrl ||
          styleOf(before) !== styleOf(button)
        ) {
          await updateTemplateButton(id, button.buttonId, {
            nameButton: button.nameButton,
            buttonUrl: button.buttonUrl,
            style: styleOf(button),
          });
          baselineRef.current.set(button.buttonId, { ...button });
        }
      }
      // 5) Posições exatas da grade; linhas vazias preservam o y.
      if (working.length > 0) {
        const maxY = Math.max(...working.map((b) => b.positionY));
        const layout = Array.from({ length: maxY + 1 }, (_, y) =>
          working
            .filter((b) => b.positionY === y)
            .sort((a, b) => a.positionX - b.positionX)
            .map((b) => ({
              buttonId: b.buttonId,
              positionX: b.positionX,
              positionY: b.positionY,
            })),
        );
        await updateTemplateLayout(id, layout);
      }
      toast.success(isNew ? "Template criado." : "Template salvo.");
      onSaved();
    } catch (err) {
      // A janela continua aberta sem perder o rascunho; erro de toast.
      setButtons(working);
      setDeletedIds(pendingDeletes);
      toast.error(err instanceof Error ? err.message : "Erro ao salvar o template.");
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!templateId || deleting) return;
    setDeleting(true);
    try {
      await deleteTemplate(templateId);
      toast.success("Template excluído.");
      onDeleted();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao excluir o template.");
      setDeleting(false);
    }
  };

  const previewByY = new Map<number, DraftButton[]>();
  for (const button of [...buttons].sort(
    (a, b) => a.positionY - b.positionY || a.positionX - b.positionX,
  )) {
    const row = previewByY.get(button.positionY) ?? [];
    row.push(button);
    previewByY.set(button.positionY, row);
  }
  const previewRows: PreviewButton[][] = [...previewByY.keys()]
    .sort((a, b) => a - b)
    .map((y) =>
      (previewByY.get(y) ?? []).map((b) => ({
        name: b.nameButton,
        url: b.buttonUrl,
        style: b.style,
      })),
    );

  return (
    <BottomSheet
      ariaLabel={isNew ? "Novo template" : "Editar template"}
      title={isNew ? "Novo template" : "Editar template"}
      subtitle={
        cleanCode
          ? `Use escrevendo !${cleanCode} no início do post`
          : "Legenda e botões reutilizáveis em qualquer canal"
      }
      onClose={onClose}
      footer={
        form ? (
          <div className="grid grid-cols-2 gap-3">
            <button
              type="button"
              onClick={() => setForm(null)}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)]"
            >
              <X size={17} /> Voltar
            </button>
            <button
              type="button"
              disabled={!form.name.trim() || destinationState(form.url) !== "valid"}
              onClick={submitForm}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] disabled:opacity-50"
            >
              <Check size={17} /> {form.id === null ? "Adicionar" : "Salvar botão"}
            </button>
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-3">
            <button
              type="button"
              disabled={saving || deleting}
              onClick={onClose}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
            >
              <X size={17} /> Cancelar
            </button>
            <button
              type="button"
              disabled={!canSave}
              onClick={() => void save()}
              className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)] disabled:opacity-50"
            >
              <Check size={17} /> {saving ? "Salvando…" : "Salvar"}
            </button>
          </div>
        )
      }
    >
      {form ? (
        <ButtonFormView
          form={form}
          error={formError}
          confirmDelete={confirmBtnDelete}
          onChange={(patch) => setForm((f) => (f ? { ...f, ...patch } : f))}
          onAskDelete={() => setConfirmBtnDelete(true)}
          onCancelDelete={() => setConfirmBtnDelete(false)}
          onDelete={deleteFromForm}
        />
      ) : (
        <div className="flex flex-col gap-6">
          <div>
            <SectionLabel>Código</SectionLabel>
            <label className={`tpl-code${codeError ? " tpl-code-error" : ""}`}>
              <span aria-hidden className="tpl-code-prefix">
                !
              </span>
              <input
                value={code}
                maxLength={64}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                onChange={(e) => setCode(e.target.value.replace(/[^A-Za-z0-9_]/g, ""))}
                placeholder="promo_blackfriday"
                aria-label="Código do template"
                aria-invalid={codeError || undefined}
                className="tpl-code-input"
              />
            </label>
            <p className="mt-2 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              Letras, números e _. É assim que você chama o template no post.
            </p>
          </div>

          <div>
            <SectionLabel>Legenda</SectionLabel>
            <RichTextEditor
              value={caption}
              onChange={setCaption}
              rows={6}
              placeholder="Legenda do template…"
              ariaLabel="Legenda do template"
            />
            <p className={`tpl-counter${captionOver ? " tpl-counter-over" : ""}`}>
              {caption.length}/{MAX_CAPTION}
            </p>
          </div>

          <div>
            <SectionLabel>Botões</SectionLabel>
            <div className="grid grid-cols-2 gap-4">
              <DimensionControl
                label="Colunas"
                value={cols}
                canDecrease={cols > 1}
                canIncrease={cols < Math.max(MAX_COLS, cols) && cols < MAX_COLS}
                onChange={changeCols}
              />
              <DimensionControl
                label="Linhas"
                value={rows}
                canDecrease={rows > 1}
                canIncrease={rows < Math.max(MAX_ROWS, rows) && rows < MAX_ROWS}
                onChange={changeRows}
              />
            </div>
            <div className="mt-4">
              <ButtonGrid
                buttons={buttons}
                cols={cols}
                rows={rows}
                onAdd={openAdd}
                onEdit={openEdit}
                onMove={moveButton}
                voteEmojis={[]}
                votePos={0}
                onVoteMove={() => {}}
              />
            </div>
            <p className="mt-3 text-center text-sm font-semibold leading-relaxed text-[var(--dim)]">
              Toque numa célula vazia para adicionar, num botão para editar. Arraste para
              mover.
            </p>
          </div>

          <div>
            <SectionLabel>Prévia</SectionLabel>
            <div className="tgs-embed tgs-embed-btns tpl-preview">
              <TelegramPreview
                channel={PREVIEW_CHANNEL}
                text=""
                caption={caption}
                buttonRows={previewRows}
              />
            </div>
          </div>

          {templateId &&
            (confirmDelete ? (
              <div className="rounded-[18px] bg-[var(--error-bg)] px-5 py-5">
                <p className="font-extrabold text-[var(--error-text)]">
                  Excluir o template !{template?.code ?? cleanCode}?
                </p>
                <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--error-text)]">
                  Posts já publicados não mudam. O código para de funcionar nos próximos
                  posts.
                </p>
                <div className="mt-4 grid grid-cols-2 gap-3">
                  <button
                    type="button"
                    disabled={deleting}
                    onClick={() => setConfirmDelete(false)}
                    className="min-h-[52px] rounded-full bg-[var(--surface)] font-extrabold text-[var(--text)] disabled:opacity-50"
                  >
                    Manter
                  </button>
                  <button
                    type="button"
                    disabled={deleting}
                    onClick={() => void remove()}
                    className="min-h-[52px] rounded-full bg-[var(--error-text)] font-extrabold text-white disabled:opacity-50"
                  >
                    {deleting ? "Excluindo…" : "Excluir"}
                  </button>
                </div>
              </div>
            ) : (
              <button
                type="button"
                onClick={() => setConfirmDelete(true)}
                className="flex min-h-[52px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--error-text)]"
              >
                <Trash2 size={17} /> Excluir template
              </button>
            ))}
        </div>
      )}
    </BottomSheet>
  );
}
