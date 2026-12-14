import {
  Zap, Link2, ExternalLink, MousePointerClick, Type, SlidersHorizontal,
  MessageCircle, Headphones, Video, Image, FileText, Smile, Film,
} from 'lucide-react';
import { Channel } from '../types';
import { PerfLine } from './WaveDivider';
import { Switch } from './ui/switch';
import { Badge } from './ui/badge';

interface PermissionsTabProps {
  channel: Channel;
  handleMsgPerm: (field: string, value: boolean) => void;
  handleBtnPerm: (field: string, value: boolean) => void;
  handleDynamicLinks: (field: string, value: boolean) => void;
}

export function PermissionsTab({ channel, handleMsgPerm, handleBtnPerm, handleDynamicLinks }: PermissionsTabProps) {
  return (
  <div className="space-y-2 tab-content-wrapper">
    {/* Configurações de Reações */}
    <div className="content-card">
      <div className="content-card-header">
        <div className="content-card-icon"><Zap size={18} /></div>
        <div className="flex-1 min-w-0">
          <div className="content-card-title">Configurações de Reações</div>
          <div className="content-card-desc">
            {channel.defaultCaption?.messagePermission?.reactions ? 'Ativadas' : 'Desativadas'}
          </div>
        </div>
        <Badge variant={channel.defaultCaption?.messagePermission?.reactions ? "default" : "secondary"}>
          {channel.defaultCaption?.messagePermission?.reactions ? 'ON' : 'OFF'}
        </Badge>
      </div>
      <div className="flex items-center justify-between rounded-xl px-4 py-3 bg-muted/50 cursor-pointer transition-colors hover:bg-muted/80" onClick={() => handleMsgPerm('reactions', !channel.defaultCaption?.messagePermission?.reactions)}>
        <div className="flex items-center gap-3">
          <Zap size={16} className={channel.defaultCaption?.messagePermission?.reactions ? 'text-accent' : 'text-muted-foreground'} />
          <span className="text-sm font-medium">Ativar Reações em Posts</span>
        </div>
        <Switch checked={!!channel.defaultCaption?.messagePermission?.reactions} onCheckedChange={() => handleMsgPerm('reactions', !channel.defaultCaption?.messagePermission?.reactions)} onClick={(e: React.MouseEvent) => e.stopPropagation()} />
      </div>
    </div>

    <PerfLine accent />

    {/* Links Dinâmicos */}
    <div className="content-card">
      <div className="content-card-header">
        <div className="content-card-icon"><Link2 size={18} /></div>
        <div className="flex-1 min-w-0">
          <div className="content-card-title">Links Dinâmicos</div>
          <div className="content-card-desc">Transforma links em botões automaticamente</div>
        </div>
        <Badge variant={channel.dynamicLinks ? "default" : "secondary"}>
          {channel.dynamicLinks ? 'ON' : 'OFF'}
        </Badge>
      </div>
      <div className="flex items-center justify-between rounded-xl px-4 py-3 bg-muted/50 cursor-pointer transition-colors hover:bg-muted/80" onClick={() => handleDynamicLinks('dynamicLinks', !channel.dynamicLinks)}>
        <div className="flex items-center gap-3">
          <ExternalLink size={16} className={channel.dynamicLinks ? 'text-accent' : 'text-muted-foreground'} />
          <span className="text-sm font-medium">Ativar Links Dinâmicos</span>
        </div>
        <Switch checked={!!channel.dynamicLinks} onCheckedChange={() => handleDynamicLinks('dynamicLinks', !channel.dynamicLinks)} onClick={(e: React.MouseEvent) => e.stopPropagation()} />
      </div>

      {channel.dynamicLinks && (
        <div className="pl-6 space-y-2 mt-3 ml-4">
          <div className="text-[10px] font-bold text-muted-foreground/40 uppercase mb-2 tracking-wider">Regras de Exceção</div>
          <div className="flex items-center justify-between rounded-xl px-4 py-3 bg-muted/50 cursor-pointer transition-colors hover:bg-muted/80" onClick={() => handleDynamicLinks('dlBotButtons', !channel.dlBotButtons)}>
            <div className="flex items-center gap-3">
              <MousePointerClick size={14} className={channel.dlBotButtons ? 'text-accent' : 'text-muted-foreground'} />
              <span className="text-xs font-medium">Manter Botões do Bot</span>
            </div>
            <Switch checked={!!channel.dlBotButtons} onCheckedChange={() => handleDynamicLinks('dlBotButtons', !channel.dlBotButtons)} onClick={(e: React.MouseEvent) => e.stopPropagation()} />
          </div>
          <div className="flex items-center justify-between rounded-xl px-4 py-3 bg-muted/50 cursor-pointer transition-colors hover:bg-muted/80" onClick={() => handleDynamicLinks('dlBotCaptions', !channel.dlBotCaptions)}>
            <div className="flex items-center gap-3">
              <Type size={14} className={channel.dlBotCaptions ? 'text-accent' : 'text-muted-foreground'} />
              <span className="text-xs font-medium">Manter Legendas do Bot</span>
            </div>
            <Switch checked={!!channel.dlBotCaptions} onCheckedChange={() => handleDynamicLinks('dlBotCaptions', !channel.dlBotCaptions)} onClick={(e: React.MouseEvent) => e.stopPropagation()} />
          </div>
          <div className="flex items-center justify-between rounded-xl px-4 py-3 bg-muted/50 cursor-pointer transition-colors hover:bg-muted/80" onClick={() => handleDynamicLinks('dlBotReactions', !channel.dlBotReactions)}>
            <div className="flex items-center gap-3">
              <Zap size={14} className={channel.dlBotReactions ? 'text-accent' : 'text-muted-foreground'} />
              <span className="text-xs font-medium">Manter Reações do Bot</span>
            </div>
            <Switch checked={!!channel.dlBotReactions} onCheckedChange={() => handleDynamicLinks('dlBotReactions', !channel.dlBotReactions)} onClick={(e: React.MouseEvent) => e.stopPropagation()} />
          </div>
          <p className="text-[10px] text-muted-foreground/40 italic mt-2">
            * Estas regras só se aplicam se um link dinâmico for detectado na postagem.
          </p>
        </div>
      )}
    </div>

    <PerfLine accent />

    {/* Permissões por Tipo — combinado: legenda + botões */}
    <div className="content-card">
      <div className="content-card-header">
        <div className="content-card-icon"><SlidersHorizontal size={18} /></div>
        <div className="flex-1 min-w-0">
          <div className="content-card-title">Permissões por Tipo</div>
          <div className="content-card-desc">Ative legendas e botões para cada tipo de conteúdo</div>
        </div>
      </div>

      <div className="space-y-2">
        {([
          { key: 'message', label: 'Mensagem', desc: 'Texto simples', icon: <MessageCircle size={16} /> },
          { key: 'audio', label: 'Áudio', desc: 'Arquivos de áudio', icon: <Headphones size={16} /> },
          { key: 'video', label: 'Vídeo', desc: 'Arquivos de vídeo', icon: <Video size={16} /> },
          { key: 'photo', label: 'Foto', desc: 'Imagens e fotos', icon: <Image size={16} /> },
          { key: 'document', label: 'Arquivo', desc: 'Documentos em geral', icon: <FileText size={16} /> },
          { key: 'sticker', label: 'Sticker', desc: 'Figurinhas', icon: <Smile size={16} /> },
          { key: 'gif', label: 'GIF', desc: 'Animações', icon: <Film size={16} /> },
          { key: 'linkPreview', label: 'Link Preview', desc: 'Visualização de links', icon: <Link2 size={16} /> },
        ] as const).map((type) => {
          const msgOn = !!channel.defaultCaption?.messagePermission?.[type.key as keyof typeof channel.defaultCaption.messagePermission];
          const btnOn = !!channel.defaultCaption?.buttonsPermission?.[type.key as keyof typeof channel.defaultCaption.buttonsPermission];
          return (
            <div
              key={type.key}
              className="p-3 rounded-xl bg-muted/50 border-none animate-stagger-in"
            >
              <div className="flex items-center gap-3 mb-3">
                <span className="shrink-0 text-accent/70">{type.icon}</span>
                <div className="min-w-0">
                  <span className="text-[13px] font-semibold">{type.label}</span>
                  <p className="text-[10px] text-muted-foreground/70 truncate">{type.desc}</p>
                </div>
              </div>

              <div className="flex items-center gap-2 ml-9">
                <div
                  className={`flex items-center gap-1.5 px-3 py-2 rounded-lg cursor-pointer transition-colors flex-1 ${msgOn ? 'bg-accent/10' : 'bg-muted hover:bg-muted/80'}`}
                  onClick={() => handleMsgPerm(type.key, !msgOn)}
                >
                  <span className={`text-[11px] font-semibold ${msgOn ? 'text-accent' : 'text-muted-foreground'}`}>Legenda</span>
                  <Switch
                    size="sm"
                    checked={msgOn}
                    onCheckedChange={(checked) => handleMsgPerm(type.key, checked)}
                    onClick={(e: React.MouseEvent) => e.stopPropagation()}
                  />
                </div>

                <div
                  className={`flex items-center gap-1.5 px-3 py-2 rounded-lg cursor-pointer transition-colors flex-1 ${btnOn ? 'bg-accent/10' : 'bg-muted hover:bg-muted/80'}`}
                  onClick={() => handleBtnPerm(type.key, !btnOn)}
                >
                  <span className={`text-[11px] font-semibold ${btnOn ? 'text-accent' : 'text-muted-foreground'}`}>Botões</span>
                  <Switch
                    size="sm"
                    checked={btnOn}
                    onCheckedChange={(checked) => handleBtnPerm(type.key, checked)}
                    onClick={(e: React.MouseEvent) => e.stopPropagation()}
                  />
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  </div>
  );
}
