import { Channel } from '../types';
import { CaptionCard } from './CaptionCard';
import { NewPackCaptionCard } from './NewPackCaptionCard';
import { ReactionsCard } from './ReactionsCard';
import { NativeReactionsCard } from './NativeReactionsCard';

interface LegendasTabProps {
  channel: Channel;
  handleUpdateCaption: (text: string) => Promise<void>;
  handleUpdateNewPack: (settings: {
    caption: string;
    messageButtons: boolean;
    stickerButtons: boolean;
    messagePosition: 'above' | 'below';
    replyToSticker: boolean;
  }) => Promise<void>;
  handleUpdateReactions: (text: string) => Promise<void>;
  toast: (msg: string, type: 'success' | 'error' | 'info') => void;
}

export function LegendasTab({ channel, handleUpdateCaption, handleUpdateNewPack, handleUpdateReactions, toast }: LegendasTabProps) {
  return (
  <div className="space-y-5 tab-content-wrapper">
    <CaptionCard caption={channel.defaultCaption} onUpdate={handleUpdateCaption} />
    <NewPackCaptionCard
      caption={channel.newPackCaption}
      messageButtons={channel.newPackMessageButtons ?? true}
      stickerButtons={channel.newPackStickerButtons ?? true}
      messagePosition={channel.newPackMessagePosition ?? 'above'}
      replyToSticker={channel.newPackReplyToSticker ?? false}
      onUpdate={handleUpdateNewPack}
    />
    <ReactionsCard reactions={channel.reactions} onUpdate={handleUpdateReactions} />

    <div className="flex items-center gap-3 my-6 pt-2">
      <div className="h-px bg-border/60 flex-1" />
      <span className="text-[10px] font-bold tracking-widest text-muted-foreground/80 uppercase">OUTRAS OPÇÕES</span>
      <div className="h-px bg-border/60 flex-1" />
    </div>

    <NativeReactionsCard
      channelId={channel.id}
      enabled={channel.nativeReactionsEnabled ?? false}
      emojis={channel.nativeReactions ?? ''}
      mode={channel.nativeReactionMode ?? 'fixed'}
      toast={toast}
    />
  </div>
  );
}
