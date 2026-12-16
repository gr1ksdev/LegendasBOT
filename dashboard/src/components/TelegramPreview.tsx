import {
  ArrowLeft,
  ArrowUpRight,
  Bell,
  Eye,
  FileText,
  MoreVertical,
  Paperclip,
  Smile,
} from "lucide-react";
import type { ChannelDTO } from "../types.generated";
import { CaptionPreview } from "./CaptionPreview";
import { ChannelAvatar, channelUsername } from "./Channels";

/* Mini-tela do Telegram (validada no mock): fundo de conversa em
 * degradê com doodles, cabeçalho flutuante voltar+avatar/nome/@+⋮,
 * selo Hoje, bolha com mídia no topo, texto formatado e só o
 * conteúdo da legenda, links azuis, olho+0+horário no rodapé da
 * bolha, botões colados na largura da bolha (grade do canal/extras
 * translúcidos, cores e ↗ de URL), reações como linha verde
 * translúcida de emoji dividindo a largura e barra Transmitir
 * dentro da mini-tela. Compacta de propósito: cabeçalho + bolha +
 * botões + reações + Transmitir cabem sem rolar na janela de 80%
 * com um post típico. Título/Voltar/Confirmar ficam fora, na janela. */

export interface PreviewButton {
  name: string;
  url?: string;
  style?: string;
}

export interface PreviewMedia {
  kind: "photo" | "video" | "document";
  url?: string;
  name?: string;
  sizeLabel?: string;
}

interface Props {
  channel: ChannelDTO;
  text?: string;
  /** Só o conteúdo da legenda do canal, sem rótulo. */
  caption?: string;
  media?: PreviewMedia | null;
  /** Linhas de botões já agrupadas (grade do canal + extras). */
  buttonRows?: PreviewButton[][];
  reactions?: string[];
  /** Horário do rodapé da bolha; padrão: agora. */
  timeLabel?: string;
  /** Pílula de data acima da bolha; padrão: Hoje. */
  dateLabel?: string;
}

function buttonClass(style: string | undefined): string {
  switch (style) {
    case "primary":
      return "tg-btn-primary";
    case "success":
      return "tg-btn-success";
    case "danger":
      return "tg-btn-danger";
    default:
      return "tg-btn";
  }
}

export function TelegramPreview({
  channel,
  text = "",
  caption = "",
  media = null,
  buttonRows = [],
  reactions = [],
  timeLabel,
  dateLabel = "Hoje",
}: Props) {
  const username = channelUsername(channel);
  const time =
    timeLabel ??
    new Date().toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  const hasBubble = Boolean(media || text.trim() || caption.trim());

  return (
    <div
      aria-label="Como o post fica no Telegram"
      className="tg-screen relative overflow-hidden rounded-[26px] ring-1 ring-black/10"
    >
      {/* Cabeçalho da conversa igual ao mock: círculo translúcido
          com ←, pílula central avatar+nome+@, círculo com ⋮. */}
      <div className="absolute inset-x-2.5 top-2.5 z-10 flex items-center gap-2">
        <span className="tg-header flex size-[42px] shrink-0 items-center justify-center rounded-full shadow-lg backdrop-blur">
          <ArrowLeft size={20} aria-hidden />
        </span>
        <span className="tg-header flex h-[50px] min-w-0 flex-1 items-center gap-2.5 rounded-full py-1.5 pl-2 pr-3 shadow-lg backdrop-blur">
          <ChannelAvatar channel={channel} size={38} />
          <span className="min-w-0 flex-1 leading-tight">
            <span className="block truncate text-[17px] font-semibold">
              {channel.title || "Canal sem nome"}
            </span>
            {username && (
              <span className="tg-header-dim block truncate text-[13.5px] font-medium">
                {username}
              </span>
            )}
          </span>
        </span>
        <span className="tg-header flex size-[42px] shrink-0 items-center justify-center rounded-full shadow-lg backdrop-blur">
          <MoreVertical size={20} aria-hidden />
        </span>
      </div>

      <div className="flex flex-col items-start px-2.5 pb-1.5 pt-[62px]">
        {/* Selo do dia */}
        <span className="tg-badge mx-auto rounded-full px-2.5 py-0.5 text-xs font-extrabold shadow-sm">
          {dateLabel}
        </span>

        <div className="mt-2 flex w-full max-w-[94%] flex-col gap-[3px]">
          {hasBubble && (
            <div
              className={`tg-bubble min-w-0 overflow-hidden rounded-[16px] rounded-bl-[6px] shadow-sm ${
                media?.url && media.kind !== "document" ? "w-full" : ""
              }`}
            >
              {media?.kind === "photo" && media.url && (
                <img src={media.url} alt="" className="block max-h-80 w-full object-cover" />
              )}
              {media?.kind === "video" && media.url && (
                <video
                  src={media.url}
                  controls
                  preload="metadata"
                  playsInline
                  className="block max-h-80 w-full bg-black"
                />
              )}
              <div className="min-w-0 px-3 pb-1.5 pt-2">
                {media?.kind === "document" && (
                  <div className="mb-1.5 flex items-center gap-2.5">
                    <span className="flex size-[38px] shrink-0 items-center justify-center rounded-full bg-[#2481cc] text-white">
                      <FileText size={18} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-extrabold">
                        {media.name || "Arquivo"}
                      </span>
                      {media.sizeLabel && (
                        <span className="tg-bubble-dim block text-[13px] font-semibold">
                          {media.sizeLabel}
                        </span>
                      )}
                    </span>
                  </div>
                )}
                {text.trim() && <CaptionPreview text={text} emptyText="" />}
                {caption.trim() && (
                  <div className={text.trim() || media ? "mt-2" : undefined}>
                    <CaptionPreview text={caption} emptyText="" />
                  </div>
                )}
                <p className="tg-bubble-dim mt-0.5 flex items-center justify-end gap-1 text-[11px] font-semibold">
                  <Eye size={13} aria-hidden />
                  <span>0</span>
                  <span>{time}</span>
                </p>
              </div>
            </div>
          )}

          {/* Botões colados, largura total da bolha; texto inteiro,
              quebrando em vez de truncar feio. */}
          {buttonRows.map((row, rowIndex) => (
            <div key={`row-${rowIndex}`} className="flex gap-[3px]">
              {row.map((button, i) => (
                <span
                  key={`${button.name}-${i}`}
                  className={`relative flex min-h-[32px] min-w-0 flex-1 items-center justify-center rounded-[9px] px-2.5 py-1 text-center text-[13px] font-bold leading-tight shadow-sm ${buttonClass(button.style)}`}
                >
                  <span className="break-words">{button.name}</span>
                  {button.url && (
                    <ArrowUpRight
                      size={12}
                      aria-hidden
                      className="absolute right-1 top-1 shrink-0 opacity-80"
                    />
                  )}
                </span>
              ))}
            </div>
          ))}

          {/* Reações: linha verde translúcida dividindo a largura */}
          {reactions.length > 0 && (
            <div className="flex gap-[3px]" aria-label="Reações do post">
              {reactions.map((emoji, i) => (
                <span
                  key={`${emoji}-${i}`}
                  className="tg-reaction flex min-h-[32px] min-w-0 flex-1 items-center justify-center rounded-[9px] text-lg leading-none shadow-sm"
                >
                  {emoji}
                </span>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Barra Transmitir igual ao mock: pílula translúcida com
          emoji, texto cinza, sino e clipe, círculo azul com anel
          branco na extrema direita. */}
      <div className="flex items-center gap-2 px-2.5 pb-2.5 pt-1.5">
        <div className="tg-broadcast flex h-[50px] min-w-0 flex-1 items-center gap-2.5 rounded-full pl-3.5 pr-3.5 shadow-md backdrop-blur">
          <Smile size={24} aria-hidden className="shrink-0" />
          <span className="min-w-0 flex-1 truncate text-[15.5px] font-medium">
            Transmitir
          </span>
          <Bell size={21} aria-hidden className="shrink-0" />
          <Paperclip size={21} aria-hidden className="shrink-0" />
        </div>
        <span
          aria-hidden
          className="flex size-[40px] shrink-0 items-center justify-center rounded-full bg-[#3390ec] shadow-md"
        >
          <span className="size-[18px] rounded-full border-[2.5px] border-white" />
        </span>
      </div>
    </div>
  );
}
