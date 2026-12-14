import { Dispatch, SetStateAction } from 'react';
import { ArrowLeft, Layers } from 'lucide-react';
import { Button as ShadButton } from './ui/button';
import { UserTemplatesManager } from './UserTemplatesManager';

interface TemplatesPageProps {
  setShowTemplatesModal: Dispatch<SetStateAction<boolean>>;
  toast: (msg: string, type: 'success' | 'error' | 'info') => void;
}

export function TemplatesPage({ setShowTemplatesModal, toast }: TemplatesPageProps) {
  return (
  <div className="app-layout channel-dashboard templates-page flex flex-col min-h-dvh bg-background">
    <div className="sticky top-0 z-50 flex items-center gap-3 px-4 py-3 bg-card/90 backdrop-blur-md border-b border-border/80 shrink-0">
      <ShadButton variant="ghost" size="icon" onClick={() => setShowTemplatesModal(false)} className="-ml-1 text-muted-foreground hover:text-foreground">
        <ArrowLeft size={20} />
      </ShadButton>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <Layers className="size-4 text-purple-400" />
          <h1 className="text-base font-bold text-foreground leading-none">Meus Templates</h1>
        </div>
        <p className="text-xs text-muted-foreground mt-1 truncate">
          Crie e gerencie seus templates de legendas e botões.
        </p>
      </div>
    </div>
    <div className="main-content flex-1 p-4 overflow-y-auto pb-10">
      <UserTemplatesManager toast={toast} />
    </div>
  </div>
  );
}
