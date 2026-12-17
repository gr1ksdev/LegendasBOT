import { useState } from "react";
import {
  ChevronDown,
  Film,
  FileText,
  Headphones,
  Image,
  Link2,
  MessageCircle,
  Send,
  SlidersHorizontal,
  Smile,
  Users,
  Video,
  Zap,
} from "lucide-react";
import {
  fetchUserInfo,
  transferChannel,
  updateButtonsPermission,
  updateDynamicLinks,
  updateMessagePermission,
} from "../api/channels";
import type { ChannelDTO, PermissionDTO, UserLookupDTO } from "../types.generated";
import { toast } from "./Toast";

/* Aba Config do canal: transferir posse no topo (tema troca pelo
 * ícone do header), reações em posts, links dinâmicos (com as
 * exceções da legacy) e permissões por tipo (legenda/botões, card
 * recolhível). Nomes e campos vêm da
 * PermissionsTab da dashboard antiga — nada inventado.
 * Switch salva na hora (PUT do objeto inteiro, contrato atual),
 * otimista, e reverte se a API recusar. */

type PermKey =
  | "message"
  | "audio"
  | "video"
  | "photo"
  | "document"
  | "sticker"
  | "gif"
  | "linkPreview";

const TYPES: { key: PermKey; label: string; icon: typeof MessageCircle }[] = [
  { key: "message", label: "Mensagem", icon: MessageCircle },
  { key: "audio", label: "Áudio", icon: Headphones },
  { key: "video", label: "Vídeo", icon: Video },
  { key: "photo", label: "Foto", icon: Image },
  { key: "document", label: "Arquivo", icon: FileText },
  { key: "sticker", label: "Sticker", icon: Smile },
  { key: "gif", label: "GIF", icon: Film },
  { key: "linkPreview", label: "Link Preview", icon: Link2 },
];

type Group = "captionPerms" | "buttonsPerms" | "dynamicLinks";

function permValue(perms: PermissionDTO | undefined, key: PermKey | "reactions"): boolean {
  // Sem objeto de permissões, vale o default do model: tudo ligado.
  if (!perms) return true;
  return Boolean(perms[key]);
}

export function ChannelConfig({
  channel,
  loading,
  isOwner = true,
  onChannelUpdated,
  onTransferred,
}: {
  channel: ChannelDTO;
  loading: boolean;
  /** Falso em canal de outro dono (admin): sem transferir posse. */
  isOwner?: boolean;
  onChannelUpdated: (updated: ChannelDTO) => void;
  onTransferred: () => void;
}) {
  const [permsOpen, setPermsOpen] = useState(false);
  const [saving, setSaving] = useState<Partial<Record<Group, boolean>>>({});

  const msgPerms = channel.defaultCaption?.messagePermission;
  const btnPerms = channel.defaultCaption?.buttonsPermission;
  const reactionsOn = permValue(msgPerms, "reactions");

  const activeTypes = TYPES.filter(
    (t) => permValue(msgPerms, t.key) || (t.key !== "linkPreview" && permValue(btnPerms, t.key)),
  ).length;

  /** Salva um grupo: otimista, reverte e avisa se a API recusar.
   * Switches do grupo ficam desabilitados durante o PUT pra um
   * segundo toque não montar payload sobre estado velho. */
  async function saveGroup(
    group: Group,
    updated: ChannelDTO,
    request: () => Promise<void>,
    okMessage: string,
    okKind: "success" | "info",
  ) {
    const previous = channel;
    setSaving((prev) => ({ ...prev, [group]: true }));
    onChannelUpdated(updated);
    try {
      await request();
      toast[okKind](okMessage);
    } catch (err) {
      onChannelUpdated(previous);
      toast.error(err instanceof Error ? err.message : "Erro ao salvar a configuração");
    } finally {
      setSaving((prev) => ({ ...prev, [group]: false }));
    }
  }

  function withMsgPerms(patch: Partial<Record<PermKey | "reactions", boolean>>): ChannelDTO {
    const base: PermissionDTO = {
      linkPreview: permValue(msgPerms, "linkPreview"),
      message: permValue(msgPerms, "message"),
      audio: permValue(msgPerms, "audio"),
      video: permValue(msgPerms, "video"),
      photo: permValue(msgPerms, "photo"),
      document: permValue(msgPerms, "document"),
      sticker: permValue(msgPerms, "sticker"),
      gif: permValue(msgPerms, "gif"),
      reactions: reactionsOn,
      ...patch,
    };
    return {
      ...channel,
      defaultCaption: channel.defaultCaption
        ? { ...channel.defaultCaption, messagePermission: base }
        : channel.defaultCaption,
    };
  }

  function toggleMsgPerm(key: PermKey | "reactions", label: string, value: boolean) {
    const updated = withMsgPerms({ [key]: value });
    const perms = updated.defaultCaption?.messagePermission;
    if (!perms) return;
    void saveGroup(
      "captionPerms",
      updated,
      () =>
        updateMessagePermission(channel.id, {
          linkPreview: perms.linkPreview,
          message: perms.message,
          audio: perms.audio,
          video: perms.video,
          photo: perms.photo,
          document: perms.document,
          sticker: perms.sticker,
          gif: perms.gif,
          reactions: Boolean(perms.reactions),
        }),
      key === "reactions"
        ? value
          ? "Reações ativadas"
          : "Reações desativadas"
        : `Legenda em ${label} ${value ? "ativada" : "desativada"}`,
      value ? "success" : "info",
    );
  }

  function toggleBtnPerm(key: Exclude<PermKey, "linkPreview">, label: string, value: boolean) {
    const base: PermissionDTO = {
      linkPreview: permValue(btnPerms, "linkPreview"),
      message: permValue(btnPerms, "message"),
      audio: permValue(btnPerms, "audio"),
      video: permValue(btnPerms, "video"),
      photo: permValue(btnPerms, "photo"),
      document: permValue(btnPerms, "document"),
      sticker: permValue(btnPerms, "sticker"),
      gif: permValue(btnPerms, "gif"),
      [key]: value,
    };
    const updated: ChannelDTO = {
      ...channel,
      defaultCaption: channel.defaultCaption
        ? { ...channel.defaultCaption, buttonsPermission: base }
        : channel.defaultCaption,
    };
    void saveGroup(
      "buttonsPerms",
      updated,
      () =>
        updateButtonsPermission(channel.id, {
          message: base.message,
          audio: base.audio,
          video: base.video,
          photo: base.photo,
          document: base.document,
          sticker: base.sticker,
          gif: base.gif,
        }),
      `Botões em ${label} ${value ? "ativados" : "desativados"}`,
      value ? "success" : "info",
    );
  }

  function toggleDynamic(
    field: "dynamicLinks" | "dlBotButtons" | "dlBotCaptions" | "dlBotReactions",
    label: string,
    value: boolean,
  ) {
    const settings = {
      dynamicLinks: channel.dynamicLinks,
      dlBotButtons: channel.dlBotButtons,
      dlBotCaptions: channel.dlBotCaptions,
      dlBotReactions: channel.dlBotReactions,
      [field]: value,
    };
    void saveGroup(
      "dynamicLinks",
      { ...channel, ...settings },
      () => updateDynamicLinks(channel.id, settings),
      `${label} ${value ? "ativados" : "desativados"}`,
      value ? "success" : "info",
    );
  }

  const captionDisabled = loading || Boolean(saving.captionPerms) || !channel.defaultCaption;
  const buttonsDisabled = loading || Boolean(saving.buttonsPerms) || !channel.defaultCaption;
  const dynamicDisabled = loading || Boolean(saving.dynamicLinks);

  return (
    <div className="flex flex-col gap-3.5">
      {/* ── Transferir posse (só o dono; admin em canal alheio não vê) ── */}
      {isOwner && (
        <TransferCard channel={channel} disabled={loading} onTransferred={onTransferred} />
      )}

      {/* ── Reações ── */}
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
        <CardTitle icon={Zap} title="Reações" />
        <div className="mt-4">
          <ToggleRow
            label="Ativar Reações em Posts"
            checked={reactionsOn}
            disabled={captionDisabled}
            onChange={(value) => toggleMsgPerm("reactions", "Reações", value)}
          />
        </div>
      </div>

      {/* ── Links dinâmicos ── */}
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
        <CardTitle icon={Link2} title="Links dinâmicos" />
        <p className="mt-2 text-sm font-semibold leading-relaxed text-[var(--dim)]">
          Transforma links em botões automaticamente
        </p>
        <div className="mt-4 flex flex-col gap-2">
          <ToggleRow
            label="Ativar Links Dinâmicos"
            checked={channel.dynamicLinks}
            disabled={dynamicDisabled}
            onChange={(value) => toggleDynamic("dynamicLinks", "Links Dinâmicos", value)}
          />
          {channel.dynamicLinks && (
            <>
              <p className="mt-2 px-1 text-xs font-extrabold uppercase tracking-wider text-[var(--dim)]">
                Regras de exceção
              </p>
              <ToggleRow
                label="Manter Botões do Bot"
                checked={channel.dlBotButtons}
                disabled={dynamicDisabled}
                onChange={(value) => toggleDynamic("dlBotButtons", "Botões do Bot", value)}
              />
              <ToggleRow
                label="Manter Legendas do Bot"
                checked={channel.dlBotCaptions}
                disabled={dynamicDisabled}
                onChange={(value) => toggleDynamic("dlBotCaptions", "Legendas do Bot", value)}
              />
              <ToggleRow
                label="Manter Reações do Bot"
                checked={channel.dlBotReactions}
                disabled={dynamicDisabled}
                onChange={(value) => toggleDynamic("dlBotReactions", "Reações do Bot", value)}
              />
              <p className="px-1 text-xs font-semibold italic leading-relaxed text-[var(--dim)]">
                * Estas regras só se aplicam se um link dinâmico for detectado na postagem.
              </p>
            </>
          )}
        </div>
      </div>

      {/* ── Permissões por tipo ── */}
      <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
        <button
          type="button"
          aria-expanded={permsOpen}
          onClick={() => setPermsOpen((open) => !open)}
          className="flex w-full items-center gap-4 text-left"
        >
          <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
            <SlidersHorizontal size={22} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate font-extrabold leading-snug text-[var(--text)]">
              Permissões por tipo
            </span>
            <span className="mt-0.5 block truncate text-sm font-semibold text-[var(--dim)]">
              {activeTypes} de 8 tipos ativos
            </span>
          </span>
          <ChevronDown
            size={22}
            className={`shrink-0 text-[var(--dim)] transition-transform ${permsOpen ? "rotate-180" : ""}`}
          />
        </button>

        {permsOpen && (
          <div className="mt-5">
            <div className="grid grid-cols-[1fr_64px_64px] items-center gap-2 px-1 pb-2">
              <span className="text-xs font-extrabold uppercase tracking-wider text-[var(--dim)]">
                Tipo
              </span>
              <span className="text-center text-xs font-extrabold uppercase tracking-wider text-[var(--dim)]">
                Legenda
              </span>
              <span className="text-center text-xs font-extrabold uppercase tracking-wider text-[var(--dim)]">
                Botões
              </span>
            </div>
            <div className="flex flex-col">
              {TYPES.map((type, index) => (
                <div
                  key={type.key}
                  className={`grid grid-cols-[1fr_64px_64px] items-center gap-2 px-1 py-2.5 ${
                    index > 0 ? "border-t border-[var(--border)]" : ""
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-2.5">
                    <type.icon size={17} className="shrink-0 text-[var(--accent)]" />
                    <span className="truncate text-sm font-extrabold text-[var(--text)]">
                      {type.label}
                    </span>
                  </span>
                  <span className="flex justify-center">
                    <Switch
                      label={`Legenda em ${type.label}`}
                      checked={permValue(msgPerms, type.key)}
                      disabled={captionDisabled}
                      onChange={(value) => toggleMsgPerm(type.key, type.label, value)}
                    />
                  </span>
                  <span className="flex justify-center">
                    {type.key === "linkPreview" ? (
                      // buttonsPermission não tem linkPreview no backend:
                      // sem switch morto (a legacy mostrava um que não salvava).
                      <span aria-hidden className="font-extrabold text-[var(--dim)]">
                        —
                      </span>
                    ) : (
                      <Switch
                        label={`Botões em ${type.label}`}
                        checked={permValue(btnPerms, type.key)}
                        disabled={buttonsDisabled}
                        onChange={(value) =>
                          toggleBtnPerm(
                            type.key as Exclude<PermKey, "linkPreview">,
                            type.label,
                            value,
                          )
                        }
                      />
                    )}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

    </div>
  );
}

function CardTitle({ icon: Icon, title }: { icon: typeof Zap; title: string }) {
  return (
    <div className="flex items-center gap-4">
      <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--surface-soft)] text-[var(--accent)]">
        <Icon size={22} />
      </span>
      <span className="min-w-0 flex-1 truncate font-extrabold leading-snug text-[var(--text)]">
        {title}
      </span>
    </div>
  );
}

function Switch({
  label,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative h-8 w-[52px] shrink-0 rounded-full transition-colors disabled:opacity-50 ${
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

function ToggleRow({
  label,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex w-full items-center gap-4 rounded-[18px] bg-[var(--surface-soft)] px-4 py-4">
      <span className="min-w-0 flex-1 truncate font-extrabold leading-snug text-[var(--text)]">
        {label}
      </span>
      <Switch label={label} checked={checked} disabled={disabled} onChange={onChange} />
    </div>
  );
}

/* Transferir posse: busca o novo dono por ID/@username, mostra quem
 * é e só transfere após confirmação (mesmo fluxo da legacy). */
function TransferCard({
  channel,
  disabled,
  onTransferred,
}: {
  channel: ChannelDTO;
  disabled: boolean;
  onTransferred: () => void;
}) {
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [candidate, setCandidate] = useState<UserLookupDTO | null>(null);

  async function lookup() {
    const query = input.trim().replace(/^@/, "");
    if (!query) return;
    setBusy(true);
    try {
      const user = await fetchUserInfo(query);
      setCandidate(user);
    } catch {
      toast.error(
        `Não foi possível encontrar nenhum usuário com o ID ou Username "${input.trim()}". Verifique e tente novamente.`,
      );
    } finally {
      setBusy(false);
    }
  }

  async function confirm() {
    if (!candidate) return;
    setBusy(true);
    try {
      await transferChannel(candidate.id, channel.id);
      setCandidate(null);
      setInput("");
      toast.success("Posse transferida com sucesso.");
      onTransferred();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Erro ao transferir a posse");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="rounded-[var(--radius)] bg-[var(--surface)] p-4 shadow-sm">
      <CardTitle icon={Users} title="Transferir posse" />
      <p className="mt-2 text-sm font-semibold leading-relaxed text-[var(--dim)]">
        Passe a administração para outro usuário
      </p>
      <div className="mt-4 flex flex-col gap-2">
        <input
          type="text"
          value={input}
          disabled={disabled || busy}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") void lookup();
          }}
          placeholder="ID ou Username do novo dono"
          aria-label="ID ou Username do novo dono"
          autoCapitalize="none"
          autoCorrect="off"
          className="min-h-[52px] w-full rounded-[18px] bg-[var(--surface-soft)] px-4 font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] focus:ring-2 focus:ring-[var(--accent)] disabled:opacity-50"
        />
        <button
          type="button"
          disabled={disabled || busy || !input.trim()}
          onClick={() => void lookup()}
          className="flex min-h-[52px] w-full items-center justify-center gap-2 rounded-full bg-[var(--surface-soft)] font-extrabold text-[var(--text)] active:scale-[0.99] disabled:opacity-50"
        >
          <Send size={16} /> {busy && !candidate ? "Buscando…" : "Transferir"}
        </button>
      </div>

      {candidate && (
        <div
          role="alertdialog"
          aria-modal="true"
          aria-label="Confirmar transferência"
          className="fixed inset-0 z-50 flex items-end justify-center bg-black/50 p-4 sm:items-center"
          onClick={() => !busy && setCandidate(null)}
        >
          <div
            className="w-full max-w-[400px] rounded-[var(--radius)] bg-[var(--surface)] p-5 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <p className="font-black text-[var(--text)]">Confirmar transferência</p>
            <p className="mt-1 text-sm font-semibold leading-relaxed text-[var(--dim)]">
              Você tem certeza que deseja transferir a posse para {candidate.first_name}
              {candidate.username ? ` (@${candidate.username})` : ""}? Você perderá o acesso de
              dono.
            </p>
            <div className="mt-5 grid grid-cols-2 gap-2">
              <button
                type="button"
                disabled={busy}
                onClick={() => setCandidate(null)}
                className="min-h-[52px] rounded-full bg-[var(--surface-soft)] px-3 font-extrabold text-[var(--text)] disabled:opacity-50"
              >
                Cancelar
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void confirm()}
                className="min-h-[52px] rounded-full bg-[var(--error-text)] font-extrabold text-white disabled:opacity-50"
              >
                {busy ? "Transferindo…" : "Confirmar"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
