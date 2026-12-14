import { AlertTriangle, ArrowLeft } from 'lucide-react';
import { Button as ShadButton } from './ui/button';

interface AuthErrorScreenProps {
  authError: string;
}

export function AuthErrorScreen({ authError }: AuthErrorScreenProps) {
    let displayMessage = authError || 'Não foi possível autenticar. Tente novamente pelo Telegram.';
    
    try {
      if (displayMessage.startsWith('{')) {
        const parsed = JSON.parse(displayMessage);
        displayMessage = parsed.message || parsed.error || displayMessage;
      }
    } catch (e) {}

    return (
      <div className="app-layout">
        <div className="main-content" style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', minHeight: '60vh', gap: 16, textAlign: 'center' }}>
          <div style={{ width: 64, height: 64, borderRadius: 20, background: 'var(--danger-soft)', display: 'flex', alignItems: 'center', justifyContent: 'center', marginBottom: 8 }}>
            <AlertTriangle size={32} style={{ color: 'var(--danger)' }} />
          </div>
          <h2 style={{ fontSize: 20, fontWeight: 800 }}>Ops! Acesso negado</h2>
          <p style={{ fontSize: 15, color: 'var(--hint)', maxWidth: 320, lineHeight: 1.6 }}>{displayMessage}</p>
          <ShadButton variant="default" onClick={() => window.location.href = '/me/channels'} className="mt-3 min-w-[200px]">
            <ArrowLeft size={18} /> Voltar para Meus Canais
          </ShadButton>
        </div>
      </div>
    );
}
