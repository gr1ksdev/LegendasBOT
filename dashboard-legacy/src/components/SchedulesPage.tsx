import { Dispatch, ReactNode, SetStateAction } from 'react';
import { ArrowLeft } from 'lucide-react';
import { Button as ShadButton } from './ui/button';

interface SchedulesPageProps {
  setShowSchedulesModal: Dispatch<SetStateAction<boolean>>;
  children: ReactNode;
}

export function SchedulesPage({ setShowSchedulesModal, children }: SchedulesPageProps) {
  return (
  <div className="app-layout channel-dashboard schedule-page flex flex-col min-h-dvh bg-background">
    <div className="sticky top-0 z-50 flex items-center gap-3 px-4 py-3 bg-card/90 backdrop-blur-md border-b border-border/80 shrink-0">
      <ShadButton variant="ghost" size="icon" onClick={() => setShowSchedulesModal(false)} className="-ml-1 text-muted-foreground hover:text-foreground">
        <ArrowLeft size={20} />
      </ShadButton>
      <div className="min-w-0 flex-1">
        <h1 className="text-base font-bold text-foreground leading-tight">Todos os Agendamentos</h1>
        <p className="text-xs text-muted-foreground truncate">Visualize e gerencie todos os agendamentos de postagens.</p>
      </div>
    </div>
    <div className="main-content flex-1 p-4 overflow-y-auto pb-24">
        {children}
    </div>
  </div>
  );
}
