import { Dispatch, SetStateAction } from 'react';
import { ArrowLeft, Menu } from 'lucide-react';
import { DashboardData } from '../types';

interface DashboardTopBarProps {
  setShowSideMenu: Dispatch<SetStateAction<boolean>>;
  data: DashboardData | null;
}

export function DashboardTopBar({ setShowSideMenu, data }: DashboardTopBarProps) {
  return (
  <div className="top-bar animate-stagger-in flex items-center justify-between">
    <div className="flex items-center">
      <button
        className="sidebar-trigger-btn mr-2"
        onClick={() => setShowSideMenu(true)}
        title="Abrir Menu"
      >
        <Menu size={22} />
      </button>
    </div>

    {(sessionStorage.getItem('navSource') === 'admin' || data?.user?.is_admin) && (
      <button
        type="button"
        onClick={() => {
          sessionStorage.removeItem('navSource');
          window.location.href = '/admin/dash?tab=channels';
        }}
        className="flex items-center gap-1.5 text-xs font-semibold text-muted-foreground hover:text-foreground transition-colors py-1.5 px-2.5 rounded-lg hover:bg-white/10 cursor-pointer ml-auto"
        title="Voltar ao Painel Admin"
      >
        <ArrowLeft size={14} />
        <span>Painel Admin</span>
      </button>
    )}
  </div>
  );
}
