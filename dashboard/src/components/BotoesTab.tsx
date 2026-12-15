import { useEffect, useRef, useState } from "react";
import { Check, LayoutGrid, Minus, Pencil, Plus, Trash2, X } from "lucide-react";
import { createButton, deleteButton, updateButton, updateButtonsLayout } from "../api/buttons";
import type { ButtonDTO, ChannelDTO } from "../types.generated";
import { BottomSheet } from "./BottomSheet";

/* Aba Botões: primeira visão é o preview como no Telegram (sem
 * grade, sem células vazias, agrupado por linha positionY e
 * ordenado por positionX). Editar abre a janela 80% com grade
 * compacta 5x5 inicial, colunas/linhas ajustáveis, arrastar com o
 * dedo, tocar célula vazia adiciona e tocar botão edita
 * (nome, URL e cor). Fechar sem salvar preserva o rascunho;
 * Cancelar descarta. */

const DEFAULT_COLS = 5;
const DEFAULT_ROWS = 5;
const MAX_COLS = 8;
const MAX_ROWS = 12;

type ButtonStyle = "" | "primary" | "success" | "danger";

const STYLE_OPTIONS: { id: ButtonStyle; label: string; bg: string }[] = [
  { id: "", label: "Padrão", bg: "var(--surface-soft)" },
  { id: "primary", label: "Azul", bg: "#2481cc" },
  { id: "success", label: "Verde", bg: "#0ea573" },
  { id: "danger", label: "Vermelho", bg: "#e83e3e" },
];

interface DraftButton extends ButtonDTO {
  isNew?: boolean;
}

interface Feedback {
  kind: "success" | "error";
  text: string;
}

interface ButtonForm {
  id: string | null; // null = adicionando
  x: number;
  y: number;
  name: string;
  url: string;
  style: ButtonStyle;
}

function styleOf(button: ButtonDTO): ButtonStyle {
  return button.style === "primary" || button.style === "success" || button.style === "danger"
    ? button.style
    : "";
}

function buttonColors(style: ButtonStyle): React.CSSProperties {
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

function sorted(buttons: DraftButton[]): DraftButton[] {
  return [...buttons].sort((a, b) => a.positionY - b.positionY || a.positionX - b.positionX);
}

function fingerprint(buttons: DraftButton[]): string {
  return JSON.stringify(
    sorted(buttons).map((b) => [b.buttonId, b.nameButton, b.buttonUrl, styleOf(b), b.positionX, b.positionY]),
  );
}

function neededCols(buttons: DraftButton[]): number {
  return Math.max(DEFAULT_COLS, ...buttons.map((b) => b.positionX + 1));
}

function neededRows(buttons: DraftButton[]): number {
  return Math.max(DEFAULT_ROWS, ...buttons.map((b) => b.positionY + 1));
}

/** Mesmo tratamento de URL da dashboard antiga. */
function processUrl(url: string): string {
  const u = url.trim();
  const lower = u.toLowerCase();
  if (u.startsWith("@")) return `https://t.me/${u.slice(1).replace(/^\/+/, "")}`;
  if (lower.startsWith("t.me/")) return `https://t.me/${u.slice(5).replace(/^\/+/, "")}`;
  if (lower.startsWith("telegram.me/")) return `https://t.me/${u.slice("telegram.me/".length).replace(/^\/+/, "")}`;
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
    if ((parsed.hostname === "t.me" || parsed.hostname === "telegram.me") && !parsed.pathname.replace(/\//g, "")) {
      return false;
    }
    return true;
  } catch {
    return false;
  }
}

export function BotoesTab({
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
  const saved: DraftButton[] = channel.buttons ?? [];
  const [draft, setDraft] = useState<DraftButton[]>(saved);
  const [deletedIds, setDeletedIds] = useState<string[]>([]);
  const [cols, setCols] = useState(() => neededCols(saved));
  const [rows, setRows] = useState(() => neededRows(saved));
  const [sheetOpen, setSheetOpen] = useState(false);
  const [form, setForm] = useState<ButtonForm | null>(null);
  const [formError, setFormError] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [gridError, setGridError] = useState("");
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState<Feedback | null>(null);

  const dirty = fingerprint(draft) !== fingerprint(saved) || deletedIds.length > 0;

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  useEffect(() => () => onDirtyChange(false), [onDirtyChange]);

  // Detalhe do canal chegando depois sincroniza o rascunho só se
  // ele ainda estiver igual ao salvo anterior (sem edição), igual
  // ao cuidado da aba Legendas.
  const prevSavedRef = useRef(fingerprint(saved));
  useEffect(() => {
    const prev = prevSavedRef.current;
    const next = fingerprint(saved);
    prevSavedRef.current = next;
    if (prev === next) return;
    setDraft((current) => {
      if (fingerprint(current) !== prev) return current;
      setCols((c) => Math.max(c, neededCols(saved)));
      setRows((r) => Math.max(r, neededRows(saved)));
      return saved;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channel.buttons]);

  useEffect(() => {
    if (feedback?.kind !== "success") return;
    const t = setTimeout(() => setFeedback(null), 4000);
    return () => clearTimeout(t);
  }, [feedback]);

  const openSheet = () => {
    if (feedback?.kind === "success") setFeedback(null);
    setGridError("");
    setSheetOpen(true);
  };

  const cancelAll = () => {
    setDraft(saved);
    setDeletedIds([]);
    setCols(neededCols(saved));
    setRows(neededRows(saved));
    setForm(null);
    setConfirmDelete(false);
    setGridError("");
    setFeedback(null);
    setSheetOpen(false);
  };

  const changeCols = (next: number) => {
    if (next < 1 || next > Math.max(MAX_COLS, cols)) return;
    const outside = draft.filter((b) => b.positionX >= next);
    if (outside.length > 0) {
      setGridError(
        `Não dá para reduzir: ${outside.map((b) => `"${b.nameButton}"`).join(", ")} ficaria fora da grade. Mova ou exclua antes.`,
      );
      return;
    }
    setGridError("");
    setCols(next);
  };

  const changeRows = (next: number) => {
    if (next < 1 || next > Math.max(MAX_ROWS, rows)) return;
    const outside = draft.filter((b) => b.positionY >= next);
    if (outside.length > 0) {
      setGridError(
        `Não dá para reduzir: ${outside.map((b) => `"${b.nameButton}"`).join(", ")} ficaria fora da grade. Mova ou exclua antes.`,
      );
      return;
    }
    setGridError("");
    setRows(next);
  };

  const moveButton = (id: string, x: number, y: number) => {
    setGridError("");
    setDraft((current) => {
      const moving = current.find((b) => b.buttonId === id);
      if (!moving || (moving.positionX === x && moving.positionY === y)) return current;
      // Soltar em cima de outro botão troca os dois de lugar.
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
    setConfirmDelete(false);
    setForm({ id: null, x, y, name: "", url: "", style: "" });
  };

  const openEdit = (button: DraftButton) => {
    setFormError("");
    setConfirmDelete(false);
    setForm({
      id: button.buttonId,
      x: button.positionX,
      y: button.positionY,
      name: button.nameButton,
      url: button.buttonUrl,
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
    if (!validUrl(form.url)) {
      setFormError("Informe uma URL válida (ex.: https://… ou @canal).");
      return;
    }
    const url = processUrl(form.url);
    if (form.id === null) {
      const tempId = `new-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
      setDraft((current) => [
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
      setDraft((current) =>
        current.map((b) =>
          b.buttonId === form.id ? { ...b, nameButton: name, buttonUrl: url, style: form.style } : b,
        ),
      );
    }
    setForm(null);
    setGridError("");
  };

  const deleteFromForm = () => {
    if (!form?.id) return;
    const target = draft.find((b) => b.buttonId === form.id);
    setDraft((current) => current.filter((b) => b.buttonId !== form.id));
    if (target && !target.isNew) {
      setDeletedIds((current) => [...current, target.buttonId]);
    }
    setForm(null);
    setConfirmDelete(false);
  };

  const saveAll = async () => {
    if (saving) return;
    if (!dirty) {
      setSheetOpen(false);
      return;
    }
    setSaving(true);
    setFeedback(null);
    let working = [...draft];
    let pendingDeletes = [...deletedIds];
    try {
      // Excluir primeiro libera o limite de botões do canal.
      for (const id of pendingDeletes) {
        await deleteButton(channel.id, id);
        pendingDeletes = pendingDeletes.filter((d) => d !== id);
        setDeletedIds(pendingDeletes);
      }
      // Criar os novos e trocar o id temporário pelo real, para
      // uma nova tentativa não duplicar se algo falhar no meio.
      for (const button of working.filter((b) => b.isNew)) {
        const created = await createButton(channel.id, {
          nameButton: button.nameButton,
          buttonUrl: button.buttonUrl,
          style: styleOf(button),
        });
        working = working.map((b) =>
          b.buttonId === button.buttonId ? { ...b, buttonId: created.buttonId, isNew: false } : b,
        );
        setDraft(working);
      }
      // Atualizar nome/URL/cor dos existentes que mudaram.
      const savedById = new Map(saved.map((b) => [b.buttonId, b]));
      for (const button of working) {
        const before = savedById.get(button.buttonId);
        if (!before) continue;
        if (
          before.nameButton !== button.nameButton ||
          before.buttonUrl !== button.buttonUrl ||
          styleOf(before) !== styleOf(button)
        ) {
          await updateButton(channel.id, button.buttonId, {
            nameButton: button.nameButton,
            buttonUrl: button.buttonUrl,
            style: styleOf(button),
          });
        }
      }
      // Posições exatas; linhas vazias preservam o y.
      if (working.length > 0) {
        const maxY = Math.max(...working.map((b) => b.positionY));
        const layout = Array.from({ length: maxY + 1 }, (_, y) =>
          working
            .filter((b) => b.positionY === y)
            .sort((a, b) => a.positionX - b.positionX)
            .map((b) => ({ buttonId: b.buttonId, positionX: b.positionX, positionY: b.positionY })),
        );
        await updateButtonsLayout(channel.id, layout);
      }
      const finalButtons = sorted(working).map(({ isNew: _isNew, ...b }) => b);
      setDraft(finalButtons);
      setDeletedIds([]);
      onChannelUpdated({ ...channel, buttons: finalButtons });
      setSheetOpen(false);
      setFeedback({ kind: "success", text: "Botões salvos." });
    } catch (err) {
      // Erro dentro da janela, sem perder as alterações do rascunho.
      setDraft(working);
      setDeletedIds(pendingDeletes);
      setFeedback({
        kind: "error",
        text: err instanceof Error ? err.message : "Erro ao salvar os botões.",
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <section aria-label="Botões" className="flex flex-col">
      <div className="mb-7">
        <h2 className="text-lg font-black text-[var(--text)]">Botões</h2>
        <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          {channel.title || "Canal sem nome"}
        </p>
      </div>

      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-6 shadow-sm">
        <div className="flex items-center gap-4">
          <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
            <LayoutGrid size={22} />
          </span>
          <span className="min-w-0 flex-1 truncate font-extrabold leading-snug text-[var(--text)]">
            Botões do canal
          </span>
          <button
            type="button"
            disabled={loading}
            onClick={openSheet}
            aria-haspopup="dialog"
            className="flex min-h-[48px] shrink-0 items-center gap-1.5 rounded-full bg-[var(--surface-soft)] px-4 font-extrabold text-[var(--accent)] active:scale-95 disabled:opacity-50"
          >
            <Pencil size={15} /> Editar
          </button>
        </div>
        <div className="mt-4 flex flex-wrap items-center gap-2">
          <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--accent)]">
            {draft.length === 1 ? "1 botão" : `${draft.length} botões`}
          </span>
          {dirty && (
            <span className="whitespace-nowrap rounded-full bg-[var(--surface-soft)] px-3 py-1 text-xs font-extrabold text-[var(--dim)]">
              Alterações não salvas
            </span>
          )}
        </div>

        {feedback && !sheetOpen && <FeedbackBanner feedback={feedback} />}

        <div className="mt-6">
          {draft.length > 0 ? (
            <ButtonsPreview buttons={draft} />
          ) : (
            <p className="rounded-[18px] bg-[var(--surface-soft)] px-5 py-5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              Nenhum botão ainda. Toque em Editar para adicionar.
            </p>
          )}
        </div>
      </div>

      {sheetOpen && (
        <BottomSheet
          ariaLabel="Editar botões"
          title="Editar botões"
          onClose={() => {
            setForm(null);
            setSheetOpen(false);
          }}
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
                  onClick={submitForm}
                  className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--accent)] font-extrabold text-[var(--on-accent)]"
                >
                  <Check size={17} /> {form.id === null ? "Adicionar" : "Salvar botão"}
                </button>
              </div>
            ) : (
              <div className="grid grid-cols-2 gap-3">
                <button
                  type="button"
                  disabled={saving}
                  onClick={cancelAll}
                  className="flex min-h-[56px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] disabled:opacity-50"
                >
                  <X size={17} /> Cancelar
                </button>
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => void saveAll()}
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
              confirmDelete={confirmDelete}
              onChange={(patch) => setForm((f) => (f ? { ...f, ...patch } : f))}
              onAskDelete={() => setConfirmDelete(true)}
              onCancelDelete={() => setConfirmDelete(false)}
              onDelete={deleteFromForm}
            />
          ) : (
            <div className="flex flex-col gap-6">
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

              <ButtonGrid
                buttons={draft}
                cols={cols}
                rows={rows}
                onAdd={openAdd}
                onEdit={openEdit}
                onMove={moveButton}
              />

              {gridError && (
                <p role="alert" className="rounded-2xl bg-[var(--error-bg)] px-5 py-4 text-sm font-bold leading-relaxed text-[var(--error-text)]">
                  {gridError}
                </p>
              )}
              {feedback?.kind === "error" && <FeedbackBanner feedback={feedback} inSheet />}

              {draft.length > 0 && (
                <div>
                  <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">Prévia</p>
                  <ButtonsPreview buttons={draft} compact />
                </div>
              )}
            </div>
          )}
        </BottomSheet>
      )}
    </section>
  );
}

/** Preview como no Telegram: só botões existentes, por linha. */
function ButtonsPreview({ buttons, compact = false }: { buttons: DraftButton[]; compact?: boolean }) {
  const rows = new Map<number, DraftButton[]>();
  for (const button of sorted(buttons)) {
    const row = rows.get(button.positionY) ?? [];
    row.push(button);
    rows.set(button.positionY, row);
  }
  return (
    <div className={`flex flex-col ${compact ? "gap-2" : "gap-3"}`}>
      {[...rows.entries()].map(([y, row]) => (
        <div key={y} className={`flex ${compact ? "gap-2" : "gap-3"}`}>
          {row.map((button) => (
            <span
              key={button.buttonId}
              className={`flex min-w-0 flex-1 items-center justify-center truncate rounded-full px-3 font-extrabold ${
                compact ? "min-h-[44px] text-sm" : "min-h-[56px]"
              }`}
              style={buttonColors(styleOf(button))}
            >
              <span className="truncate">{button.nameButton}</span>
            </span>
          ))}
        </div>
      ))}
    </div>
  );
}

function DimensionControl({
  label,
  value,
  canDecrease,
  canIncrease,
  onChange,
}: {
  label: string;
  value: number;
  canDecrease: boolean;
  canIncrease: boolean;
  onChange: (value: number) => void;
}) {
  return (
    <div>
      <p className="mb-2 text-center text-sm font-extrabold text-[var(--dim)]">{label}</p>
      <div className="flex items-center justify-center gap-3">
        <button
          type="button"
          aria-label={`Diminuir ${label.toLowerCase()}`}
          disabled={!canDecrease}
          onClick={() => onChange(value - 1)}
          className="flex h-11 w-11 items-center justify-center rounded-full border-2 border-[var(--border)] text-[var(--text)] active:scale-95 disabled:opacity-35"
        >
          <Minus size={18} />
        </button>
        <span className="min-w-[2ch] text-center text-2xl font-black text-[var(--text)]">{value}</span>
        <button
          type="button"
          aria-label={`Aumentar ${label.toLowerCase()}`}
          disabled={!canIncrease}
          onClick={() => onChange(value + 1)}
          className="flex h-11 w-11 items-center justify-center rounded-full border-2 border-[var(--border)] text-[var(--text)] active:scale-95 disabled:opacity-35"
        >
          <Plus size={18} />
        </button>
      </div>
    </div>
  );
}

interface DragState {
  id: string;
  startX: number;
  startY: number;
  x: number;
  y: number;
  width: number;
  height: number;
  active: boolean;
}

function ButtonGrid({
  buttons,
  cols,
  rows,
  onAdd,
  onEdit,
  onMove,
}: {
  buttons: DraftButton[];
  cols: number;
  rows: number;
  onAdd: (x: number, y: number) => void;
  onEdit: (button: DraftButton) => void;
  onMove: (id: string, x: number, y: number) => void;
}) {
  const [drag, setDrag] = useState<DragState | null>(null);
  const [overKey, setOverKey] = useState<string | null>(null);
  const dragRef = useRef<DragState | null>(null);
  // Depois de um arrasto, o navegador ainda dispara um click na
  // célula onde o dedo soltou (que já virou célula vazia com o
  // botão movido) — sem suprimir, esse click abre "adicionar".
  const suppressClickUntilRef = useRef(0);
  const clickSuppressed = () => Date.now() < suppressClickUntilRef.current;

  const byCell = new Map(buttons.map((b) => [`${b.positionX},${b.positionY}`, b]));
  const draggingButton = drag ? buttons.find((b) => b.buttonId === drag.id) : undefined;

  const cellAtPoint = (clientX: number, clientY: number): string | null => {
    const el = document.elementFromPoint(clientX, clientY);
    const cell = el?.closest<HTMLElement>("[data-cell]");
    return cell?.dataset.cell ?? null;
  };

  const onPointerDown = (event: React.PointerEvent<HTMLButtonElement>, button: DraftButton) => {
    const rect = event.currentTarget.getBoundingClientRect();
    const state: DragState = {
      id: button.buttonId,
      startX: event.clientX,
      startY: event.clientY,
      x: event.clientX,
      y: event.clientY,
      width: rect.width,
      height: rect.height,
      active: false,
    };
    dragRef.current = state;
    setDrag(state);
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLButtonElement>) => {
    const current = dragRef.current;
    if (!current) return;
    const moved = Math.hypot(event.clientX - current.startX, event.clientY - current.startY);
    const next = { ...current, x: event.clientX, y: event.clientY, active: current.active || moved > 10 };
    dragRef.current = next;
    setDrag(next);
    if (next.active) setOverKey(cellAtPoint(event.clientX, event.clientY));
  };

  const onPointerUp = (event: React.PointerEvent<HTMLButtonElement>, button: DraftButton) => {
    const current = dragRef.current;
    dragRef.current = null;
    setDrag(null);
    setOverKey(null);
    if (!current) return;
    if (!current.active) {
      onEdit(button);
      return;
    }
    suppressClickUntilRef.current = Date.now() + 400;
    event.preventDefault();
    const key = cellAtPoint(event.clientX, event.clientY);
    if (!key) return;
    const [x, y] = key.split(",").map(Number);
    onMove(button.buttonId, x, y);
  };

  const onPointerCancel = () => {
    if (dragRef.current?.active) suppressClickUntilRef.current = Date.now() + 400;
    dragRef.current = null;
    setDrag(null);
    setOverKey(null);
  };

  return (
    <div
      className="grid gap-2"
      style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
      aria-label={`Grade de botões ${cols} por ${rows}`}
    >
      {Array.from({ length: rows }, (_, y) =>
        Array.from({ length: cols }, (_, x) => {
          const key = `${x},${y}`;
          const button = byCell.get(key);
          const isOver = drag?.active && overKey === key;
          if (!button) {
            return (
              <button
                key={key}
                type="button"
                data-cell={key}
                aria-label={`Adicionar botão na coluna ${x + 1}, linha ${y + 1}`}
                onClick={() => {
                  if (clickSuppressed()) return;
                  onAdd(x, y);
                }}
                className={`flex h-14 items-center justify-center rounded-2xl border-2 border-dashed text-[var(--dim)] active:scale-95 ${
                  isOver ? "border-[var(--accent)] bg-[var(--surface-soft)]" : "border-[var(--border)]"
                }`}
              >
                <Plus size={18} />
              </button>
            );
          }
          const isDragging = drag?.active && drag.id === button.buttonId;
          return (
            <button
              key={key}
              type="button"
              data-cell={key}
              aria-label={`Botão ${button.nameButton}. Toque para editar, arraste para mover.`}
              onPointerDown={(e) => onPointerDown(e, button)}
              onPointerMove={onPointerMove}
              onPointerUp={(e) => onPointerUp(e, button)}
              onPointerCancel={onPointerCancel}
              className={`flex h-14 touch-none select-none items-center justify-center rounded-2xl px-1 text-xs font-extrabold ${
                isDragging ? "opacity-35" : ""
              } ${isOver && !isDragging ? "ring-2 ring-[var(--accent)]" : ""}`}
              style={buttonColors(styleOf(button))}
            >
              <span className="pointer-events-none truncate">{button.nameButton}</span>
            </button>
          );
        }),
      )}

      {drag?.active && draggingButton && (
        <span
          aria-hidden
          className="pointer-events-none fixed z-[60] flex items-center justify-center rounded-2xl px-1 text-xs font-extrabold shadow-2xl"
          style={{
            ...buttonColors(styleOf(draggingButton)),
            width: drag.width,
            height: drag.height,
            left: drag.x - drag.width / 2,
            top: drag.y - drag.height / 2,
          }}
        >
          <span className="truncate">{draggingButton.nameButton}</span>
        </span>
      )}
    </div>
  );
}

function ButtonFormView({
  form,
  error,
  confirmDelete,
  onChange,
  onAskDelete,
  onCancelDelete,
  onDelete,
}: {
  form: ButtonForm;
  error: string;
  confirmDelete: boolean;
  onChange: (patch: Partial<ButtonForm>) => void;
  onAskDelete: () => void;
  onCancelDelete: () => void;
  onDelete: () => void;
}) {
  return (
    <div className="flex flex-col gap-6">
      <p className="text-sm font-semibold text-[var(--dim)]">
        {form.id === null
          ? `Novo botão na coluna ${form.x + 1}, linha ${form.y + 1}.`
          : `Botão na coluna ${form.x + 1}, linha ${form.y + 1}.`}
      </p>

      <label className="block">
        <span className="mb-2 block text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">Nome</span>
        <input
          value={form.name}
          maxLength={64}
          onChange={(e) => onChange({ name: e.target.value })}
          placeholder="Ex.: Site"
          aria-label="Nome do botão"
          className="min-h-[56px] w-full rounded-2xl bg-[var(--surface-soft)] px-5 font-bold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
        />
      </label>

      <label className="block">
        <span className="mb-2 block text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">URL</span>
        <input
          value={form.url}
          inputMode="url"
          onChange={(e) => onChange({ url: e.target.value })}
          placeholder="https://… ou @canal"
          aria-label="URL do botão"
          className="min-h-[56px] w-full rounded-2xl bg-[var(--surface-soft)] px-5 font-bold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)]"
        />
      </label>

      <div>
        <p className="mb-3 text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">Cor</p>
        <div className="grid grid-cols-2 gap-3" role="group" aria-label="Cor do botão">
          {STYLE_OPTIONS.map((option) => (
            <button
              key={option.id || "default"}
              type="button"
              aria-pressed={form.style === option.id}
              aria-label={`Cor ${option.label}`}
              onClick={() => onChange({ style: option.id })}
              className={`relative flex min-h-[52px] items-center justify-center rounded-full px-4 text-center font-extrabold ${
                form.style === option.id ? "ring-2 ring-[var(--accent)]" : ""
              }`}
              style={buttonColors(option.id)}
            >
              <span
                aria-hidden
                className="absolute left-4 h-5 w-5 shrink-0 rounded-full border border-black/10"
                style={{ background: option.bg }}
              />
              <span className="text-center leading-none">{option.label}</span>
              {form.style === option.id && <Check size={15} className="absolute right-4 shrink-0" />}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <p role="alert" className="rounded-2xl bg-[var(--error-bg)] px-5 py-4 text-sm font-bold leading-relaxed text-[var(--error-text)]">
          {error}
        </p>
      )}

      {form.id !== null &&
        (confirmDelete ? (
          <div className="rounded-[18px] bg-[var(--error-bg)] px-5 py-5">
            <p className="font-extrabold text-[var(--error-text)]">Excluir este botão?</p>
            <div className="mt-4 grid grid-cols-2 gap-3">
              <button
                type="button"
                onClick={onCancelDelete}
                className="min-h-[52px] rounded-full bg-[var(--surface)] font-extrabold text-[var(--text)]"
              >
                Manter
              </button>
              <button
                type="button"
                onClick={onDelete}
                className="min-h-[52px] rounded-full bg-[var(--error-text)] font-extrabold text-white"
              >
                Excluir
              </button>
            </div>
          </div>
        ) : (
          <button
            type="button"
            onClick={onAskDelete}
            className="flex min-h-[52px] items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--error-text)]"
          >
            <Trash2 size={17} /> Excluir botão
          </button>
        ))}
    </div>
  );
}

function FeedbackBanner({ feedback, inSheet = false }: { feedback: Feedback; inSheet?: boolean }) {
  const success = feedback.kind === "success";
  return (
    <p
      role={success ? "status" : "alert"}
      className={`${inSheet ? "" : "mt-6"} flex items-center gap-2.5 rounded-2xl px-5 py-4 text-sm font-bold leading-relaxed`}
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
