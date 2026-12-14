import type { AuthState } from '../hooks/useDashboardBootstrap';

interface LoadingScreenProps {
  authState: AuthState;
}

export function LoadingScreen({ authState }: LoadingScreenProps) {
  return (
  <div className="app-layout">
    <div className="main-content space-y-4" style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', minHeight: '60vh', gap: 12 }}>
      <div className="auth-spinner" />
      <p style={{ fontSize: 14, color: 'var(--hint)', fontWeight: 500 }}>
        {authState === 'authenticating' ? 'Autenticando...' : 'Carregando dados...'}
      </p>
    </div>
  </div>
  );
}
