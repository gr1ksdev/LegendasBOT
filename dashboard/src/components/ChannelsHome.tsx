import { Dispatch, ReactNode, SetStateAction } from 'react';
import { Hash, Calendar, ChevronRight, Shield, ExternalLink, FileText } from 'lucide-react';
import { Channel, User } from '../types';
import { Button as ShadButton } from './ui/button';
import { UserAvatar } from './UserAvatar';

interface ChannelsHomeProps {
  isChannels: boolean;
  channel: Channel | undefined;
  user: User | undefined;
  displayName: string;
  avatarUrl?: string;
  getGreeting: () => string;
  getGreetingIcon: () => ReactNode;
  setShowTemplatesModal: Dispatch<SetStateAction<boolean>>;
  setShowSchedulesModal: Dispatch<SetStateAction<boolean>>;
  navigateToChannel: (id: number) => void;
}

export function ChannelsHome({
  isChannels, channel, user, displayName, avatarUrl, getGreeting, getGreetingIcon,
  setShowTemplatesModal, setShowSchedulesModal, navigateToChannel,
}: ChannelsHomeProps) {
  return (
  <div className="space-y-3">
    {isChannels && (
      <>
        <div className="action-card animate-stagger-in">
          <div className="action-card-icon" style={avatarUrl ? { overflow: 'hidden', padding: 0 } : undefined}>
            {avatarUrl
              ? <UserAvatar photoUrl={avatarUrl} name={displayName} />
              : getGreetingIcon()}
          </div>
          <div className="action-card-body">
            <div className="action-card-title text-[15px] font-bold">{getGreeting()}, <span style={{ color: 'var(--accent)' }}>{displayName}</span></div>
            <div className="action-card-desc">Selecione um canal para gerenciar suas configurações.</div>
          </div>
        </div>

        <div className="action-card animate-stagger-in" onClick={() => setShowTemplatesModal(true)}>
          <div className="action-card-icon">
            <FileText size={22} />
          </div>
          <div className="action-card-body">
            <div className="action-card-title">Meus Templates</div>
            <div className="action-card-desc">Gerencie legendas, botões e templates do Post Builder</div>
          </div>
          <ChevronRight size={18} className="action-card-chevron" />
        </div>

        <div className="action-card animate-stagger-in" onClick={() => setShowSchedulesModal(true)}>
          <div className="action-card-icon">
            <Calendar size={22} />
          </div>
          <div className="action-card-body">
            <div className="action-card-title">Agendamentos</div>
            <div className="action-card-desc">Visualize e gerencie os agendamentos de todos os seus canais</div>
          </div>
          <ChevronRight size={18} className="action-card-chevron" />
        </div>
      </>
    )}

    <div className="space-y-2">
      {isChannels && (
        <div className="section-heading">
          <span className="section-heading-text">Canais Encontrados</span>
          <span className="section-heading-line" />
        </div>
      )}

      {user?.channels && user?.channels.length > 0 && isChannels ? (
        user?.channels.map((c: Channel) => (
          <div
            key={c.id}
            className="action-card animate-stagger-in"
            onClick={() => navigateToChannel(c.id)}
          >
            <div className="action-card-icon" style={{ width: 40, height: 40 }}>
              <Hash size={18} />
            </div>
            <div className="action-card-body">
              <div className="action-card-title truncate">{c.title}</div>
              <div className="action-card-desc">ID: {c.id}</div>
            </div>
            <ChevronRight size={16} className="action-card-chevron" />
          </div>
        ))
      ) : (!channel ? (
        <div className="content-card py-8">
          <div className="flex flex-col items-center text-center px-4">
            <div className="flex items-center justify-center size-16 rounded-2xl mb-5" style={{ background: 'var(--accent-soft)' }}>
              <Shield size={32} style={{ color: 'var(--accent)' }} />
            </div>
            <h3 className="text-lg font-bold mb-2">Mantenha seu canal organizado</h3>
            <p className="text-sm text-muted-foreground mb-2 leading-relaxed max-w-sm">
              O LegendasBOT ajuda a gerenciar botões, legendas automáticas e permissões de forma simples e rápida.
            </p>
            <p className="text-sm text-muted-foreground/70 mb-6 max-w-sm">
              Para começar, adicione este bot como <strong className="text-foreground">administrador</strong> no seu canal do Telegram.
            </p>
            <div className="w-full h-px bg-border mb-6" />
            <h4 className="text-sm font-semibold mb-3">Fique por dentro das novidades!</h4>
            <p className="text-sm text-muted-foreground mb-4">
              Entre no nosso canal oficial para acompanhar atualizações, dicas e novos recursos.
            </p>
            <ShadButton
              variant="default"
              className="w-full"
              onClick={() => window.open('https://t.me/LegendasBOTTopic', '_blank', 'noopener,noreferrer')}
            >
              <span className="inline-flex items-center justify-center gap-2 text-[15px] font-semibold">
                <ExternalLink size={20} className="shrink-0" />
                Entrar no Canal de Atualizações
              </span>
            </ShadButton>
          </div>
        </div>
      ) : null)}
    </div>

  </div>
  );
}
