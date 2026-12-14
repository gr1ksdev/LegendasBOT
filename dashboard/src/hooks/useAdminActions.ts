import { useCallback, Dispatch, SetStateAction } from 'react';
import { AuditResult } from '../types';
import { sendAdminNotice, NoticeButton, NoticeRequest, NoticeTarget, fetchAuditCheckBot } from '../api';
import { isAdminDashRoute, AdminTabId } from '../lib/routes';

interface UseAdminActionsParams {
  noticeMessage: string;
  noticeImageUrl: string;
  noticeMediaType: 'photo' | 'video' | 'animation';
  noticeTarget: NoticeTarget;
  noticeTargetId: string;
  noticeButtons: NoticeButton[];
  setNoticeMessage: Dispatch<SetStateAction<string>>;
  setNoticeImageUrl: Dispatch<SetStateAction<string>>;
  setNoticeMediaType: Dispatch<SetStateAction<'photo' | 'video' | 'animation'>>;
  setNoticeTarget: Dispatch<SetStateAction<NoticeTarget>>;
  setNoticeTargetId: Dispatch<SetStateAction<string>>;
  setNoticeButtons: Dispatch<SetStateAction<NoticeButton[]>>;
  setIsSendingNotice: Dispatch<SetStateAction<boolean>>;
  setAuditResults: Dispatch<SetStateAction<AuditResult[] | null>>;
  setAuditLoading: Dispatch<SetStateAction<boolean>>;
  setAdminSelectedUserId: Dispatch<SetStateAction<number | null>>;
  setAdminActiveTab: Dispatch<SetStateAction<AdminTabId>>;
  toast: (message: string, type?: 'success' | 'info' | 'error') => void;
}

export function useAdminActions({
  noticeMessage, noticeImageUrl, noticeMediaType, noticeTarget, noticeTargetId, noticeButtons,
  setNoticeMessage, setNoticeImageUrl, setNoticeMediaType, setNoticeTarget, setNoticeTargetId, setNoticeButtons,
  setIsSendingNotice, setAuditResults, setAuditLoading,
  setAdminSelectedUserId, setAdminActiveTab, toast,
}: UseAdminActionsParams) {
  const parseNoticeTargetIds = useCallback((raw: string) => {
    return raw
      .split(/[\s,;]+/)
      .map(v => v.trim())
      .filter(Boolean)
      .map(v => Number.parseInt(v, 10))
      .filter(v => Number.isFinite(v) && v !== 0);
  }, []);

  const handleSendNotice = useCallback(async () => {
    if (!noticeMessage.trim()) {
      toast('A mensagem não pode estar vazia', 'error');
      return;
    }

    const specificTarget = noticeTarget === 'single' || noticeTarget === 'user_ids' || noticeTarget === 'channel_ids';
    const targetIds = specificTarget ? parseNoticeTargetIds(noticeTargetId) : [];
    if (specificTarget && targetIds.length === 0) {
      toast('Informe pelo menos um ID válido', 'error');
      return;
    }

    setIsSendingNotice(true);
    try {
      const tg = window.Telegram?.WebApp;
      const initData = tg?.initData || '';

      const payload: NoticeRequest = {
        message: noticeMessage,
        imageUrl: noticeImageUrl,
        mediaType: noticeMediaType,
        target: noticeTarget,
        targetId: noticeTarget === 'single' ? targetIds[0] : undefined,
        targetIds: noticeTarget === 'user_ids' || noticeTarget === 'channel_ids' ? targetIds : undefined,
        buttons: noticeButtons
      };

      const idempotencyKey = typeof crypto !== 'undefined' && 'randomUUID' in crypto
        ? crypto.randomUUID()
        : `${Date.now()}-${Math.random()}`;
      const response = await sendAdminNotice(initData, payload, idempotencyKey);
      const enqueued = response?.data?.enqueued;
      toast(
        typeof enqueued === 'number'
          ? `Broadcast enfileirado para ${enqueued} destinatário(s).`
          : 'Broadcast iniciado. O envio será processado em segundo plano.',
        'success',
      );
      setNoticeMessage('');
      setNoticeImageUrl('');
      setNoticeMediaType('photo');
      setNoticeTargetId('');
      setNoticeButtons([]);
    } catch (err: any) {
      toast(err.message || 'Erro ao enviar mensagem', 'error');
    } finally {
      setIsSendingNotice(false);
    }
  }, [noticeMessage, noticeImageUrl, noticeMediaType, noticeTarget, noticeTargetId, noticeButtons, parseNoticeTargetIds, toast]);

  const handleRunAudit = useCallback(async () => {
    setAuditLoading(true);
    try {
      const res = await fetchAuditCheckBot();
      if (res.success) {
        const auditData = Array.isArray(res.data) ? res.data : [];
        setAuditResults(auditData);
        if (auditData.length === 0) {
          toast("Varredura concluída: nenhum canal com @XavolaBot.", "success");
        } else {
          toast(`Auditoria concluída: ${auditData.length} usuários afetados`, "info");
        }
      } else {
        throw new Error(res.message || 'Erro na auditoria');
      }
    } catch (err: any) {
      toast(err.message || 'Erro ao realizar auditoria', 'error');
    } finally {
      setAuditLoading(false);
    }
  }, [toast]);

  const handleAddNoticeButton = useCallback(() => {
    setNoticeButtons(prev => [...prev, { text: '', type: 'url', value: '' }]);
  }, []);

  const updateNoticeButton = useCallback((index: number, field: keyof NoticeButton, value: string) => {
    setNoticeButtons(prev => {
      const newBtns = [...prev];
      newBtns[index] = { ...newBtns[index], [field]: value };
      return newBtns;
    });
  }, []);

  const removeNoticeButton = useCallback((index: number) => {
    setNoticeButtons(prev => prev.filter((_, i) => i !== index));
  }, []);

  const navigateToChannel = useCallback((id: number) => {
    if (isAdminDashRoute()) {
      sessionStorage.setItem('navSource', 'admin');
    } else {
      sessionStorage.removeItem('navSource');
    }
    window.location.href = `/dashboard/${id}`;
  }, []);

  const onSelectAdminUser = useCallback((id: number | null) => {
    setAdminSelectedUserId(id);
    if (id) sessionStorage.setItem('lastAdminUserId', id.toString());
    else sessionStorage.removeItem('lastAdminUserId');
  }, []);

  const openAdminUserDetail = useCallback((id: number) => {
    setAdminSelectedUserId(id);
    sessionStorage.setItem('lastAdminUserId', id.toString());
    setAdminActiveTab('users');
  }, []);

  const openSupportNoticeForUser = useCallback((id: number) => {
    setAdminSelectedUserId(id);
    sessionStorage.setItem('lastAdminUserId', id.toString());
    setNoticeTarget('single');
    setNoticeTargetId(id.toString());
    setAdminActiveTab('notice');
  }, []);

  return {
    handleSendNotice,
    handleRunAudit,
    handleAddNoticeButton,
    updateNoticeButton,
    removeNoticeButton,
    navigateToChannel,
    onSelectAdminUser,
    openAdminUserDetail,
    openSupportNoticeForUser,
  };
}
