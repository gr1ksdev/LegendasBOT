import { Dispatch, SetStateAction, memo, lazy } from 'react';
import { AdminDashboardData, AuditResult } from '../types';
import { NoticeButton, NoticeTarget } from '../api';
import { AdminTabId } from '../lib/routes';

const AdminDashboard = lazy(() => import('./AdminDashboard').then(m => ({ default: m.AdminDashboard })));

const MemoizedAdminDashboard = memo(AdminDashboard);

interface AdminDashboardPanelProps {
  adminData: AdminDashboardData;
  activeTab: AdminTabId;
  initialLogsChannelId?: string;
  navigateToChannel: (id: number) => void;
  selectedUserId: number | null;
  onSelectUser: (id: number | null) => void;
  onOpenUserDetail: (id: number) => void;
  onMessageUser: (id: number) => void;
  noticeMessage: string;
  setNoticeMessage: Dispatch<SetStateAction<string>>;
  noticeImageUrl: string;
  setNoticeImageUrl: Dispatch<SetStateAction<string>>;
  noticeMediaType: 'photo' | 'video' | 'animation';
  setNoticeMediaType: Dispatch<SetStateAction<'photo' | 'video' | 'animation'>>;
  noticeTarget: NoticeTarget;
  setNoticeTarget: Dispatch<SetStateAction<NoticeTarget>>;
  noticeTargetId: string;
  setNoticeTargetId: Dispatch<SetStateAction<string>>;
  noticeButtons: NoticeButton[];
  handleAddNoticeButton: () => void;
  updateNoticeButton: (index: number, field: keyof NoticeButton, value: string) => void;
  removeNoticeButton: (index: number) => void;
  handleSendNotice: () => void;
  isSendingNotice: boolean;
  auditResults: AuditResult[] | null;
  setAuditResults: Dispatch<SetStateAction<AuditResult[] | null>>;
  auditLoading: boolean;
  handleRunAudit: () => void;
  toast: (message: string, type: 'success' | 'error' | 'info') => void;
}

export function AdminDashboardPanel(props: AdminDashboardPanelProps) {
  return <MemoizedAdminDashboard {...props} />;
}
