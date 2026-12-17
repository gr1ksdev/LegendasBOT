import { useEffect, useRef, useState } from "react";
import { Check, LayoutGrid, Minus, Pencil, Plus, Trash2, X } from "lucide-react";
import { createButton, deleteButton, updateButton, updateButtonsLayout } from "../api/buttons";
import { updateReactionPosition } from "../api/captions";
import type { ButtonDTO, ChannelDTO } from "../types.generated";
import {
  destinationState,
  displayDestination,
  normalizeDestination,
} from "../lib/buttonDestination";
import { BottomSheet } from "./BottomSheet";
import { DestinationInput } from "./DestinationInput";
import { VoteReactionsCard } from "./ReactionsCards";
import { TelegramPreview, type PreviewButton } from "./TelegramPreview";
import { toast } from "./Toast";

/* Aba Botões: primeira visão é a mini-tela do Telegram (bolha
 * vazia de uma linha, botões nas linhas da grade e a tira de
 * Reações/Vote na posição dela), com o card Reações/Vote abaixo.
 * Editar abre a janela 80% com grade compacta 5x5 inicial,
 * colunas/linhas ajustáveis, arrastar com o dedo (botões e a tira
 * do Vote entre as linhas), tocar célula vazia adiciona e tocar
 * botão edita (nome, URL e cor) — sem prévia dentro da janela.
 * Fechar sem salvar preserva o rascunho; Cancelar descarta. */

const DEFAULT_COLS = 5;
const DEFAULT_ROWS = 5;
export const MAX_COLS = 8;
export const MAX_ROWS = 12;

type ButtonStyle = "" | "primary" | "success" | "danger";

const STYLE_OPTIONS: { id: ButtonStyle; label: string; bg: string }[] = [
  { id: "", label: "Padrão", bg: "var(--surface-soft)" },
  { id: "primary", label: "Azul", bg: "#2481cc" },
  { id: "success", label: "Verde", bg: "#0ea573" },
  { id: "danger", label: "Vermelho", bg: "#e83e3e" },
];

export interface DraftButton extends ButtonDTO {
  isNew?: boolean;
}

export interface ButtonForm {
  id: string | null; // null = adicionando
  x: number;
  y: number;
  name: string;
  url: string;
  style: ButtonStyle;
}

export function styleOf(button: ButtonDTO): ButtonStyle {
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

export function neededCols(buttons: DraftButton[]): number {
  return Math.max(DEFAULT_COLS, ...buttons.map((b) => b.positionX + 1));
}

export function neededRows(buttons: DraftButton[]): number {
  return Math.max(DEFAULT_ROWS, ...buttons.map((b) => b.positionY + 1));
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
  // Posição salva da tira do Vote, limitada à grade inicial:
  // reactionPosition é a linha antes da qual a tira entra.
  const savedVotePos = Math.max(
    0,
    Math.min(
      neededRows(saved),
      typeof channel.reactionPosition === "number"
        ? channel.reactionPosition
        : saved.length
          ? Math.max(...saved.map((b) => b.positionY)) + 1
          : 0,
    ),
  );
  const [draft, setDraft] = useState<DraftButton[]>(saved);
  const [deletedIds, setDeletedIds] = useState<string[]>([]);
  const [cols, setCols] = useState(() => neededCols(saved));
  const [rows, setRows] = useState(() => neededRows(saved));
  const [sheetOpen, setSheetOpen] = useState(false);
  const [form, setForm] = useState<ButtonForm | null>(null);
  const [formError, setFormError] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [saving, setSaving] = useState(false);
  const [voteDirty, setVoteDirty] = useState(false);
  const [votePreview, setVotePreview] = useState(() => channel.reactions ?? "");
  const [votePos, setVotePos] = useState(savedVotePos);
  const voteEmojis = votePreview
    .split(",")
    .map((e) => e.trim())
    .filter(Boolean)
    .slice(0, 5);
  const hasVote = voteEmojis.length > 0;

  const dirty =
    fingerprint(draft) !== fingerprint(saved) ||
    deletedIds.length > 0 ||
    votePos !== savedVotePos;

  useEffect(() => {
    onDirtyChange(dirty || voteDirty);
  }, [dirty, voteDirty, onDirtyChange]);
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

  // Idem para a posição da tira: detalhe chegando depois só
  // sincroniza se o usuário ainda não arrastou a tira.
  const prevVotePosRef = useRef(savedVotePos);
  useEffect(() => {
    const prev = prevVotePosRef.current;
    prevVotePosRef.current = savedVotePos;
    if (prev === savedVotePos) return;
    setVotePos((current) => (current === prev ? savedVotePos : current));
  }, [savedVotePos]);

  const openSheet = () => {
    setSheetOpen(true);
  };

  const cancelAll = () => {
    setDraft(saved);
    setDeletedIds([]);
    setCols(neededCols(saved));
    setRows(neededRows(saved));
    setVotePos(savedVotePos);
    setForm(null);
    setConfirmDelete(false);
    setSheetOpen(false);
  };

  const changeCols = (next: number) => {
    if (next < 1 || next > Math.max(MAX_COLS, cols)) return;
    const outside = draft.filter((b) => b.positionX >= next);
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
    const outside = draft.filter((b) => b.positionY >= next);
    if (outside.length > 0) {
      toast.warning(
        `Não dá para reduzir: ${outside.map((b) => `"${b.nameButton}"`).join(", ")} ficaria fora da grade. Mova ou exclua antes.`,
      );
      return;
    }
    setRows(next);
    setVotePos((pos) => Math.min(pos, next));
  };

  const moveButton = (id: string, x: number, y: number) => {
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
    let working = [...draft];
    let pendingDeletes = [...deletedIds];
    try {
      // Posição da tira do Vote salva junto com os botões.
      if (votePos !== savedVotePos) {
        await updateReactionPosition(channel.id, votePos);
      }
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
      onChannelUpdated({ ...channel, buttons: finalButtons, reactionPosition: votePos });
      setSheetOpen(false);
      toast.success(
        votePos !== savedVotePos &&
          fingerprint(draft) === fingerprint(saved) &&
          deletedIds.length === 0
          ? "Posição das reações salva."
          : "Botões salvos.",
      );
    } catch (err) {
      // A janela continua aberta sem perder o rascunho; o erro vai de toast.
      setDraft(working);
      setDeletedIds(pendingDeletes);
      toast.error(err instanceof Error ? err.message : "Erro ao salvar os botões.");
    } finally {
      setSaving(false);
    }
  };

  // Linhas do preview mini-tela: grade agrupada por positionY;
  // a tira entra antes da primeira linha com Y >= votePos.
  const previewByY = new Map<number, DraftButton[]>();
  for (const button of sorted(draft)) {
    const row = previewByY.get(button.positionY) ?? [];
    row.push(button);
    previewByY.set(button.positionY, row);
  }
  const previewYs = [...previewByY.keys()].sort((a, b) => a - b);
  const previewRows: PreviewButton[][] = previewYs.map((y) =>
    (previewByY.get(y) ?? []).map((b) => ({
      name: b.nameButton,
      url: b.buttonUrl,
      style: b.style,
    })),
  );
  const reactionsAfterRow = previewYs.filter((y) => y < votePos).length;

  return (
    <section aria-label="Botões" className="flex flex-col">
      <div className="mb-[18px]">
        <h2 className="text-lg font-black text-[var(--text)]">Botões</h2>
        <p className="mt-1.5 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          {channel.title || "Canal sem nome"}
        </p>
      </div>

      <div
        className={`rounded-[var(--radius)] bg-[var(--surface)] p-[18px] shadow-sm ${
          draft.length > 0 || hasVote ? "btn-preview-card" : ""
        }`}
      >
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

        <div className={draft.length > 0 || hasVote ? "mt-3" : "mt-6"}>
          {draft.length > 0 || hasVote ? (
            <div className="tgs-embed tgs-embed-btns">
              <TelegramPreview
                channel={channel}
                text=""
                caption=""
                buttonRows={previewRows}
                reactions={voteEmojis}
                reactionsAfterRow={reactionsAfterRow}
              />
            </div>
          ) : (
            <p className="rounded-[18px] bg-[var(--surface-soft)] px-4 py-4 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              Nenhum botão ainda. Toque em Editar para adicionar.
            </p>
          )}
        </div>
      </div>

      <div style={{ marginTop: 40 }}>
        <VoteReactionsCard
          channel={channel}
          loading={loading}
          onChannelUpdated={onChannelUpdated}
          onDirtyChange={setVoteDirty}
          onReactionsChange={setVotePreview}
        />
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
                voteEmojis={voteEmojis}
                votePos={votePos}
                onVoteMove={setVotePos}
              />

              {hasVote && (
                <p className="vote-hint">
                  Arraste a tira de Reações / Vote para mudar a linha dela entre os botões.
                </p>
              )}
            </div>
          )}
        </BottomSheet>
      )}
    </section>
  );
}

export function DimensionControl({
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
}

interface VoteDragState {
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
  fromPos: number;
}

export function ButtonGrid({
  buttons,
  cols,
  rows,
  onAdd,
  onEdit,
  onMove,
  voteEmojis,
  votePos,
  onVoteMove,
}: {
  buttons: DraftButton[];
  cols: number;
  rows: number;
  onAdd: (x: number, y: number) => void;
  onEdit: (button: DraftButton) => void;
  onMove: (id: string, x: number, y: number) => void;
  voteEmojis: string[];
  votePos: number;
  onVoteMove: (pos: number) => void;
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

  // O clone é position:fixed dentro da sheet com transform, então
  // o fixed é relativo à sheet (não à tela): sem compensar a
  // origem dela, o clone nasce deslocado pra baixo pela altura do
  // topo da janela. sheetX/sheetY são recalculados a cada move
  // (vale em qualquer altura da janela e com rolagem) e grabX/
  // grabY preservam o ponto exato onde o dedo pegou o botão.
  const onPointerDown = (event: React.PointerEvent<HTMLButtonElement>, button: DraftButton) => {
    // Multi-toque: segundo dedo não rouba nem corrompe o arrasto.
    if (dragRef.current) return;
    if (event.pointerType === "mouse" && event.button !== 0) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const sheet = event.currentTarget.closest(".bs-sheet")?.getBoundingClientRect();
    const state: DragState = {
      id: button.buttonId,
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
    };
    dragRef.current = state;
    setDrag(state);
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLButtonElement>) => {
    const current = dragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    const moved = Math.hypot(event.clientX - current.startX, event.clientY - current.startY);
    const sheet = event.currentTarget.closest(".bs-sheet")?.getBoundingClientRect();
    const next = {
      ...current,
      x: event.clientX,
      y: event.clientY,
      sheetX: sheet ? sheet.left : current.sheetX,
      sheetY: sheet ? sheet.top : current.sheetY,
      active: current.active || moved > 10,
    };
    dragRef.current = next;
    setDrag(next);
    if (next.active) setOverKey(cellAtPoint(event.clientX, event.clientY));
  };

  const onPointerUp = (event: React.PointerEvent<HTMLButtonElement>, button: DraftButton) => {
    const current = dragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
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

  const onPointerCancel = (event: React.PointerEvent<HTMLButtonElement>) => {
    if (!dragRef.current || event.pointerId !== dragRef.current.pointerId) return;
    if (dragRef.current.active) suppressClickUntilRef.current = Date.now() + 400;
    dragRef.current = null;
    setDrag(null);
    setOverKey(null);
  };

  /* Tira Reações/Vote: linha inteira entre as linhas da grade.
   * Arrastar move todos os emojis juntos; a tira apagada marca a
   * linha de destino e o clone fica sob o dedo no ponto exato da
   * pegada (mesma correção da janela dos botões). Soltar não abre
   * edição; cancelar o gesto volta pra linha inicial. */
  const [voteDrag, setVoteDrag] = useState<VoteDragState | null>(null);
  const voteDragRef = useRef<VoteDragState | null>(null);
  const gridRef = useRef<HTMLDivElement>(null);
  const stripPosRef = useRef(0);
  const hasVote = voteEmojis.length > 0;
  const stripPos = Math.max(0, Math.min(rows, votePos));

  const voteTarget = (clientY: number): number => {
    const grid = gridRef.current;
    if (!grid) return stripPosRef.current;
    let target = 0;
    grid.querySelectorAll<HTMLElement>('[data-cell^="0,"]').forEach((cell) => {
      const rect = cell.getBoundingClientRect();
      const row = Number(cell.dataset.cell?.split(",")[1]);
      if (clientY > rect.top + rect.height / 2) target = Math.max(target, row + 1);
    });
    return Math.max(0, Math.min(rows, target));
  };

  const voteMove = (event: PointerEvent) => {
    const current = voteDragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    const moved = Math.hypot(event.clientX - current.startX, event.clientY - current.startY);
    const sheet = gridRef.current?.closest(".bs-sheet")?.getBoundingClientRect();
    const next = {
      ...current,
      x: event.clientX,
      y: event.clientY,
      sheetX: sheet ? sheet.left : current.sheetX,
      sheetY: sheet ? sheet.top : current.sheetY,
      active: current.active || moved > 10,
    };
    voteDragRef.current = next;
    setVoteDrag(next);
    if (next.active) {
      const target = voteTarget(event.clientY);
      if (target !== stripPosRef.current) {
        stripPosRef.current = target;
        onVoteMove(target);
      }
    }
  };

  const voteUp = (event: PointerEvent) => {
    const current = voteDragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    voteDragRef.current = null;
    setVoteDrag(null);
    if (!current || !current.active) return;
    event.preventDefault();
    const target = voteTarget(event.clientY);
    if (target !== stripPosRef.current) {
      stripPosRef.current = target;
      onVoteMove(target);
    }
  };

  const voteCancel = (event: PointerEvent) => {
    const current = voteDragRef.current;
    if (!current || event.pointerId !== current.pointerId) return;
    voteDragRef.current = null;
    setVoteDrag(null);
    if (current?.active && current.fromPos !== stripPosRef.current) {
      stripPosRef.current = current.fromPos;
      onVoteMove(current.fromPos);
    }
  };

  const onVotePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (voteDragRef.current) return;
    if (event.button !== undefined && event.button > 0) return;
    stripPosRef.current = stripPos;
    const rect = event.currentTarget.getBoundingClientRect();
    const sheet = event.currentTarget.closest(".bs-sheet")?.getBoundingClientRect();
    const state: VoteDragState = {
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
      fromPos: stripPos,
    };
    /* A tira muda de lugar no layout durante o arrasto e o
     * navegador solta a captura do toque ao mover o nó; por isso
     * move/up/cancel escutam a janela até soltar, senão o arrasto
     * pra baixo morre no meio do caminho. */
    const winMove = (ev: PointerEvent) => voteMove(ev);
    const winUp = (ev: PointerEvent) => {
      if (ev.pointerId !== state.pointerId) return;
      window.removeEventListener("pointermove", winMove);
      window.removeEventListener("pointerup", winUp);
      window.removeEventListener("pointercancel", winCancel);
      voteUp(ev);
    };
    const winCancel = (ev: PointerEvent) => {
      if (ev.pointerId !== state.pointerId) return;
      window.removeEventListener("pointermove", winMove);
      window.removeEventListener("pointerup", winUp);
      window.removeEventListener("pointercancel", winCancel);
      voteCancel(ev);
    };
    window.addEventListener("pointermove", winMove);
    window.addEventListener("pointerup", winUp);
    window.addEventListener("pointercancel", winCancel);
    voteDragRef.current = state;
    setVoteDrag(state);
  };

  const onVoteKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "ArrowUp") {
      event.preventDefault();
      onVoteMove(Math.max(0, stripPos - 1));
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      onVoteMove(Math.min(rows, stripPos + 1));
    }
  };

  const voteInner = () => (
    <>
      <span className="vote-grip" aria-hidden>
        <svg width={10} height={18} viewBox="0 0 10 18" fill="currentColor">
          {[
            [2.5, 3],
            [7.5, 3],
            [2.5, 9],
            [7.5, 9],
            [2.5, 15],
            [7.5, 15],
          ].map(([cx, cy], i) => (
            <circle key={i} cx={cx} cy={cy} r={1.6} />
          ))}
        </svg>
      </span>
      {voteEmojis.map((emoji, i) => (
        <span key={`seg-${i}`} className="vote-seg" aria-hidden>
          {emoji}
        </span>
      ))}
    </>
  );

  const voteStrip = (
    <div
      key="vote-strip"
      role="button"
      tabIndex={0}
      aria-label={`Reações / Vote, linha ${stripPos + 1} de ${rows + 1}. Arraste para cima ou para baixo, ou use as setas, para mudar a linha.`}
      title="Reações / Vote — arraste para posicionar"
      className={`vote-strip${voteDrag?.active ? " vote-strip-drag" : ""}`}
      onPointerDown={onVotePointerDown}
      onKeyDown={onVoteKeyDown}
    >
      {voteInner()}
    </div>
  );

  const children: React.ReactNode[] = [];
  for (let y = 0; y < rows; y++) {
    if (hasVote && stripPos === y) children.push(voteStrip);
    for (let x = 0; x < cols; x++) {
      const key = `${x},${y}`;
      const button = byCell.get(key);
      const isOver = drag?.active && overKey === key;
      if (!button) {
        children.push(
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
          </button>,
        );
        continue;
      }
      const isDragging = drag?.active && drag.id === button.buttonId;
      children.push(
        <button
          key={key}
          type="button"
          data-cell={key}
          aria-label={`Botão ${button.nameButton}, coluna ${x + 1}, linha ${y + 1}. Enter edita, setas movem.`}
          onClick={(e) => {
            // Clique de teclado (Enter/Espaço) tem detail 0; o de
            // toque já foi tratado no pointerup.
            if (e.detail === 0) onEdit(button);
          }}
          onKeyDown={(e) => {
            const delta =
              e.key === "ArrowLeft"
                ? [-1, 0]
                : e.key === "ArrowRight"
                  ? [1, 0]
                  : e.key === "ArrowUp"
                    ? [0, -1]
                    : e.key === "ArrowDown"
                      ? [0, 1]
                      : null;
            if (!delta) return;
            e.preventDefault();
            const nx = Math.max(0, Math.min(cols - 1, x + delta[0]));
            const ny = Math.max(0, Math.min(rows - 1, y + delta[1]));
            if (nx !== x || ny !== y) onMove(button.buttonId, nx, ny);
          }}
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
        </button>,
      );
    }
  }
  if (hasVote && stripPos >= rows) children.push(voteStrip);

  return (
    <div
      ref={gridRef}
      className="vote-grid grid gap-2"
      style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
      aria-label={`Grade de botões ${cols} por ${rows}`}
    >
      {children}

      {drag?.active && draggingButton && (
        <span
          aria-hidden
          className="pointer-events-none fixed z-[60] flex items-center justify-center rounded-2xl px-1 text-xs font-extrabold shadow-2xl"
          style={{
            ...buttonColors(styleOf(draggingButton)),
            width: drag.width,
            height: drag.height,
            left: drag.x - drag.sheetX - drag.grabX,
            top: drag.y - drag.sheetY - drag.grabY,
          }}
        >
          <span className="truncate">{draggingButton.nameButton}</span>
        </span>
      )}

      {voteDrag?.active && (
        <span
          aria-hidden
          className="vote-strip vote-clone"
          style={{
            width: voteDrag.width,
            height: voteDrag.height,
            left: voteDrag.x - voteDrag.sheetX - voteDrag.grabX,
            top: voteDrag.y - voteDrag.sheetY - voteDrag.grabY,
          }}
        >
          {voteInner()}
        </span>
      )}
    </div>
  );
}

export function ButtonFormView({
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
        <span className="mb-2 block text-xs font-extrabold uppercase tracking-wide text-[var(--dim)]">Destino</span>
        <DestinationInput
          value={form.url}
          onChange={(url) => onChange({ url })}
          ariaLabel="Destino do botão"
          className="min-h-[56px] rounded-2xl bg-[var(--surface-soft)] px-5"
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

