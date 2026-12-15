import { ArrowLeft, ArrowUpRight, Eye, FileText, Megaphone, MoreVertical } from "lucide-react";
import type { ChannelDTO } from "../types.generated";
import { CaptionPreview } from "./CaptionPreview";
import { ChannelAvatar, channelUsername } from "./Channels";

/* Mini-tela do Telegram (validada no mock): fundo de conversa,
 * cabeçalho flutuante voltar+avatar/nome/@+⋮, selo Hoje, bolha com
 * mídia no topo, texto formatado e só o conteúdo da legenda, links
 * azuis, olho+0+horário no rodapé da bolha, botões colados na
 * largura da bolha (grade do canal/extras translúcidos, cores e ↗
 * de URL), reações como linha de emoji dividindo a largura e barra
 * Transmitir. Título/Voltar/Confirmar ficam fora, na janela. */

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
}: Props) {
  const username = channelUsername(channel);
  const time =
    timeLabel ??
    new Date().toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  const hasBubble = Boolean(media || text.trim() || caption.trim());

  return (
    <div
      aria-label="Como o post fica no Telegram"
      className="tg-screen relative overflow-hidden rounded-[24px] ring-1 ring-black/10"
    >
      {/* Cabeçalho flutuante da conversa */}
      <div className="tg-header absolute inset-x-3 top-3 z-10 flex items-center gap-2.5 rounded-full py-2 pl-3 pr-2 shadow-lg">
        <ArrowLeft size={21} aria-hidden className="shrink-0" />
        <ChannelAvatar channel={channel} size={38} />
        <span className="min-w-0 flex-1 leading-tight">
          <span className="block truncate font-extrabold">
            {channel.title || "Canal sem nome"}
          </span>
          {username && (
            <span className="tg-header-dim block truncate text-[13px] font-semibold">
              {username}
            </span>
          )}
        </span>
        <MoreVertical size={21} aria-hidden className="shrink-0" />
      </div>

      <div className="flex flex-col items-start px-3 pb-3.5 pt-[72px]">
        {/* Selo do dia */}
        <span className="tg-badge mx-auto rounded-full px-3 py-1 text-[13px] font-extrabold shadow-sm">
          Hoje
        </span>

        <div className="mt-3 flex w-full max-w-[92%] flex-col gap-1">
          {hasBubble && (
            <div className="tg-bubble overflow-hidden rounded-[18px] rounded-bl-[6px] shadow-sm">
              {media?.kind === "photo" && media.url && (
                <img src={media.url} alt="" className="max-h-80 w-full object-cover" />
              )}
              {media?.kind === "video" && media.url && (
                <video src={media.url} controls className="max-h-80 w-full" />
              )}
              <div className="px-3.5 pb-2.5 pt-2.5">
                {media?.kind === "document" && (
                  <div className="mb-2 flex items-center gap-3">
                    <span className="flex size-11 shrink-0 items-center justify-center rounded-full bg-[#2481cc] text-white">
                      <FileText size={20} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-extrabold">
                        {media.name || "Arquivo"}
                      </span>
                      {media.sizeLabel && (
                        <span className="tg-bubble-dim block text-sm font-semibold">
                          {media.sizeLabel}
                        </span>
                      )}
                    </span>
                  </div>
                )}
                {text.trim() && <CaptionPreview text={text} emptyText="" />}
                {caption.trim() && (
                  <div className={text.trim() || media ? "mt-3" : undefined}>
                    <CaptionPreview text={caption} emptyText="" />
                  </div>
                )}
                <p className="tg-bubble-dim mt-1.5 flex items-center justify-end gap-1.5 text-xs font-semibold">
                  <Eye size={14} aria-hidden />
                  <span>0</span>
                  <span>{time}</span>
                </p>
              </div>
            </div>
          )}

          {/* Botões colados, largura total da bolha */}
          {buttonRows.map((row, rowIndex) => (
            <div key={`row-${rowIndex}`} className="flex gap-1">
              {row.map((button, i) => (
                <span
                  key={`${button.name}-${i}`}
                  className={`relative flex min-h-[42px] min-w-0 flex-1 items-center justify-center rounded-[10px] px-4 text-center text-[15px] font-bold shadow-sm ${buttonClass(button.style)}`}
                >
                  <span className="truncate">{button.name}</span>
                  {button.url && (
                    <ArrowUpRight
                      size={13}
                      aria-hidden
                      className="absolute right-1.5 top-1.5 shrink-0 opacity-80"
                    />
                  )}
                </span>
              ))}
            </div>
          ))}

          {/* Reações: linha de emoji dividindo a largura */}
          {reactions.length > 0 && (
            <div className="flex gap-1" aria-label="Reações do post">
              {reactions.map((emoji, i) => (
                <span
                  key={`${emoji}-${i}`}
                  className="tg-btn flex min-h-[42px] min-w-0 flex-1 items-center justify-center rounded-[10px] text-[20px] leading-none shadow-sm"
                >
                  {emoji}
                </span>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Barra Transmitir */}
      <div className="tg-broadcast flex min-h-[48px] items-center justify-center gap-2 text-[15px] font-extrabold uppercase tracking-wide shadow-[0_-2px_12px_rgba(0,0,0,0.08)]">
        <Megaphone size={18} aria-hidden />
        Transmitir
      </div>
    </div>
  );
}
