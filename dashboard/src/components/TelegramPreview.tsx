import { Fragment, type CSSProperties } from "react";
import {
  ArrowLeft,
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

/* Mini-tela do Telegram transplantada do mock aprovado exportado
 * (Dashboard_LegendasBOT_Mock.html): estrutura e classes tgs-*
 * idênticas, sem compactação. Mídia visual é imagem/vídeo de
 * verdade em largura total; documento usa o bloco do mock. */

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
  caption?: string;
  media?: PreviewMedia | null;
  buttonRows?: PreviewButton[][];
  reactions?: string[];
  /** Índice da linha de botões antes da qual a tira de reações
   * entra (0 = topo). Sem ele, reações embaixo de tudo. */
  reactionsAfterRow?: number;
  timeLabel?: string;
  dateLabel?: string;
}

function buttonStyle(style: string | undefined): CSSProperties | undefined {
  switch (style) {
    case "primary":
      return { background: "#2481cc", color: "#fff" };
    case "success":
      return { background: "#0ea573", color: "#fff" };
    case "danger":
      return { background: "#e83e3e", color: "#fff" };
    default:
      return undefined;
  }
}

export function TelegramPreview({
  channel,
  text = "",
  caption = "",
  media = null,
  buttonRows = [],
  reactions = [],
  reactionsAfterRow,
  timeLabel,
  dateLabel = "Hoje",
}: Props) {
  const username = channelUsername(channel) || "canal";
  const time =
    timeLabel ??
    new Date().toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  const hasText = Boolean(text.trim() || caption.trim());
  const overlay = Boolean(
    media?.url && media.kind !== "document" && !hasText,
  );

  const meta = (onMedia: boolean) => (
    <p className={onMedia ? "tgs-meta tgs-meta-overlay" : "tgs-meta"}>
      <Eye size={15} aria-hidden />
      <span>0</span>
      <span>{time}</span>
    </p>
  );

  return (
    <div aria-label="Como o post fica no Telegram" className="tgs">
      <div className="tgs-head" aria-hidden="true">
        <span className="tgs-pill tgs-round">
          <ArrowLeft size={23} />
        </span>
        <span className="tgs-pill tgs-chan">
          <ChannelAvatar channel={channel} size={38} />
          <span className="tgs-chan-text">
            <span className="tgs-name">{channel.title || "Canal sem nome"}</span>
            <span className="tgs-sub">{username}</span>
          </span>
        </span>
        <span className="tgs-pill tgs-round">
          <MoreVertical size={22} />
        </span>
      </div>

      <div className="tgs-body">
        <span className="tgs-date" aria-hidden="true">
          {dateLabel}
        </span>
        <div className="tgs-bubble">
          {media?.kind === "photo" && media.url && (
            <img src={media.url} alt="" className="tgs-media" />
          )}
          {media?.kind === "video" && media.url && (
            <video src={media.url} controls playsInline className="tgs-media" />
          )}
          {media?.kind === "document" && (
            <div className="tgs-doc">
              <span className="tgs-doc-icon">
                <FileText size={22} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="tgs-doc-name">{media.name || "Arquivo"}</span>
                {media.sizeLabel && (
                  <span className="tgs-doc-size">{media.sizeLabel}</span>
                )}
              </span>
            </div>
          )}
          {!overlay && (
            <div className="tgs-text">
              {text.trim() && (
                <div className="tgs-post">
                  <CaptionPreview text={text} emptyText="" />
                </div>
              )}
              {caption.trim() && (
                <div className="tgs-caption">
                  <CaptionPreview text={caption} emptyText="" />
                </div>
              )}
              {meta(false)}
            </div>
          )}
          {overlay && meta(true)}
        </div>

        {(buttonRows.length > 0 || reactions.length > 0) && (
          <div className="tgs-kb">
            {buttonRows.map((row, rowIndex) => (
              <Fragment key={`frag-${rowIndex}`}>
                {reactions.length > 0 && reactionsAfterRow === rowIndex && (
                  <div key="reactions" className="tgs-row" aria-label="Reações do post">
                    {reactions.map((emoji, i) => (
                      <span key={`${emoji}-${i}`} className="tgs-btn tgs-react">
                        {emoji}
                      </span>
                    ))}
                  </div>
                )}
                <div key={`row-${rowIndex}`} className="tgs-row">
                  {row.map((button, i) => (
                    <span
                      key={`${button.name}-${i}`}
                      className="tgs-btn"
                      style={buttonStyle(button.style)}
                    >
                      <span className="tgs-btn-label">{button.name}</span>
                      {button.url && (
                        <span className="tgs-arrow" aria-hidden="true">
                          ↗
                        </span>
                      )}
                    </span>
                  ))}
                </div>
              </Fragment>
            ))}
            {reactions.length > 0 &&
              (reactionsAfterRow === undefined ||
                reactionsAfterRow >= buttonRows.length) && (
                <div className="tgs-row" aria-label="Reações do post">
                  {reactions.map((emoji, i) => (
                    <span key={`${emoji}-${i}`} className="tgs-btn tgs-react">
                      {emoji}
                    </span>
                  ))}
                </div>
              )}
          </div>
        )}
      </div>

      <div className="tgs-compose" aria-hidden="true">
        <Smile size={25} />
        <span className="tgs-compose-text">Transmitir</span>
        <Bell size={23} />
        <Paperclip size={22} />
        <span className="tgs-send">
          <span className="tgs-send-ring" />
        </span>
      </div>
    </div>
  );
}
