import { useState, useEffect, useCallback, memo, Suspense, lazy } from 'react';
import { DashboardData, TelegramUser, AdminDashboardData, AuditResult } from './types';
import { NoticeButton, NoticeTarget, disconnectChannel } from './api';
import { ButtonGrid } from './components/ButtonGrid';
import { DashboardInicioTab } from './components/DashboardInicioTab';
import { ErrorBoundary } from './components/ErrorBoundary';
import { TabBar, Tab } from './components/TabBar';
import { AdminLayout } from './components/admin/AdminLayout';
import { ToastProvider, useToast } from './components/Toast';
import { useTheme } from './hooks/useTheme';
import { SideMenu } from './components/SideMenu';
import { AuthErrorScreen } from './components/AuthErrorScreen';
import { LoadingScreen } from './components/LoadingScreen';
import { TemplatesPage } from './components/TemplatesPage';
import { SchedulesPage } from './components/SchedulesPage';
import { AdminDashboardPanel } from './components/AdminDashboardPanel';
import { DashboardTopBar } from './components/DashboardTopBar';
import { ChannelsHome } from './components/ChannelsHome';
import { fullName } from './components/UserAvatar';
import { LegendasTab } from './components/LegendasTab';
import { PermissionsTab } from './components/PermissionsTab';
import { useDashboardBootstrap, AuthState } from './hooks/useDashboardBootstrap';
import { useChannelActions } from './hooks/useChannelActions';
import { useAdminActions } from './hooks/useAdminActions';
import {
  getChannelIdFromUrl, isChannelsRoute, isRootRoute, isAdminDashRoute,
  getInitialAdminTabFromUrl, getInitialLogsChannelIdFromUrl, AdminTabId,
} from './lib/routes';
import {
  Sun, LayoutDashboard, Type, Grid3X3, Shield, CloudMoon, Sunrise,
} from 'lucide-react';

export type { AdminTabId } from './lib/routes';

const ScheduleTab = lazy(() => import('./components/ScheduleTab').then(m => ({ default: m.ScheduleTab })));

const BASE_TABS: Tab[] = [
  { id: 'geral', label: 'Início', icon: <LayoutDashboard size={22} /> },
  { id: 'legendas', label: 'Legendas', icon: <Type size={22} /> },
  { id: 'botoes', label: 'Botões', icon: <Grid3X3 size={22} /> },
  { id: 'permissoes', label: 'Permissões', icon: <Shield size={22} /> },
];

const DashboardContent = memo(function DashboardContent() {
  const [data, setData] = useState<DashboardData | null>(null);
  const [loading, setLoading] = useState(true);
  const [activeTab, setActiveTab] = useState('geral');
  const [adminActiveTab, setAdminActiveTab] = useState<AdminTabId>(() => getInitialAdminTabFromUrl());
  const [adminSelectedUserId, setAdminSelectedUserId] = useState<number | null>(null);
  const [tgUser, setTgUser] = useState<TelegramUser | null>(null);
  const [authState, setAuthState] = useState<AuthState>('idle');
  const [authError, setAuthError] = useState<string>('');
  const toast = useToast();
  const { theme, toggleTheme } = useTheme();

  const [adminData, setAdminData] = useState<AdminDashboardData | null>(null);
  const [noticeMessage, setNoticeMessage] = useState('');
  const [noticeImageUrl, setNoticeImageUrl] = useState('');
  const [noticeMediaType, setNoticeMediaType] = useState<'photo' | 'video' | 'animation'>('photo');
  const [noticeTarget, setNoticeTarget] = useState<NoticeTarget>('all');
  const [noticeTargetId, setNoticeTargetId] = useState<string>('');
  const [noticeButtons, setNoticeButtons] = useState<NoticeButton[]>([]);
  const [isSendingNotice, setIsSendingNotice] = useState(false);
  const [auditResults, setAuditResults] = useState<AuditResult[] | null>(null);
  const [auditLoading, setAuditLoading] = useState(false);
  const [initialLogsChannelId] = useState(() => getInitialLogsChannelIdFromUrl());
  const [showTemplatesModal, setShowTemplatesModal] = useState(false);
  const [showSchedulesModal, setShowSchedulesModal] = useState(false);
  const [showSideMenu, setShowSideMenu] = useState(false);

  useEffect(() => {
    const savedUid = sessionStorage.getItem('lastAdminUserId');
    if (savedUid) {
      setAdminSelectedUserId(parseInt(savedUid, 10));
    }
  }, []);

  const channelId = getChannelIdFromUrl();
  const isAdmin = isAdminDashRoute();
  const isRoot = isRootRoute();
  const isChannels = isChannelsRoute() || isRoot;
  const isSpecificChannel = !isAdmin && !isChannels && !!channelId;

  const handleBack = useCallback(() => {
    const source = sessionStorage.getItem('navSource');
    if (source === 'admin') {
      window.location.href = '/admin/dash';
    } else {
      window.location.href = '/me/channels';
    }
  }, []);

  useEffect(() => {
    const tg = window.Telegram?.WebApp;
    if (tg) {
      tg.ready();
      tg.expand();
      if (tg.initDataUnsafe?.user) setTgUser(tg.initDataUnsafe.user);

      if (isSpecificChannel) {
        tg.BackButton.show();
        tg.BackButton.onClick(handleBack);
      } else {
        tg.BackButton.hide();
      }
    }
    return () => {
      window.Telegram?.WebApp.BackButton.offClick(handleBack);
    };
  }, [isSpecificChannel, handleBack]);

  const handleBlacklist = useCallback(() => {
    const tg = window.Telegram?.WebApp;
    if (tg) {
      tg.showConfirm("Você está na blacklist e seu acesso ao painel foi bloqueado. Em caso de dúvidas, acione a /ouvidoria no bot.", () => {
        tg.close();
      });
    } else {
      alert("Você está na blacklist e seu acesso ao painel foi bloqueado.");
    }
  }, []);

  useDashboardBootstrap({ channelId, handleBlacklist, setLoading, setAuthState, setAuthError, setData, setAdminData });

  const {
    handleMsgPerm, handleBtnPerm, handleDynamicLinks,
    handleAddButton, handleDeleteButton, handleEditButton, handleMoveButton, handleMoveReactions,
    handleUpdateCaption, handleUpdateNewPack, handleUpdateReactions,
  } = useChannelActions({ data, setData, toast, channelId });

  const getGreeting = useCallback(() => {
    const h = new Date().getHours();
    if (h < 12) return 'Bom dia';
    if (h < 18) return 'Boa tarde';
    return 'Boa noite';
  }, []);

  const getGreetingIcon = useCallback(() => {
    const h = new Date().getHours();
    if (h < 12) return <Sunrise size={24} />;
    if (h < 18) return <Sun size={24} />;
    return <CloudMoon size={24} />;
  }, []);

  const [showDisconnect, setShowDisconnect] = useState(false);
  const [showDisconnectSuccess, setShowDisconnectSuccess] = useState(false);

  const handleDisconnect = useCallback(() => {
    setShowDisconnect(true);
  }, []);

  const [isDisconnecting, setIsDisconnecting] = useState(false);

  const confirmDisconnect = useCallback(async () => {
    setIsDisconnecting(true);
    try {
      if (!channelId) throw new Error("ID do canal não encontrado");

      const cid = parseInt(String(channelId), 10);
      const res = await disconnectChannel(cid);

      if (res.status === 204) {
        setShowDisconnectSuccess(true);
      } else {
        const errText = await res.text().catch(() => '');
        throw new Error(errText || `Erro na API (${res.status})`);
      }
    } catch (err: any) {
      toast(err.message || 'Erro ao desconectar o bot', 'error');
    } finally {
      setIsDisconnecting(false);
      setShowDisconnect(false);
    }
  }, [channelId, toast]);

  const {
    handleSendNotice, handleRunAudit,
    handleAddNoticeButton, updateNoticeButton, removeNoticeButton,
    navigateToChannel, onSelectAdminUser, openAdminUserDetail, openSupportNoticeForUser,
  } = useAdminActions({
    noticeMessage, noticeImageUrl, noticeMediaType, noticeTarget, noticeTargetId, noticeButtons,
    setNoticeMessage, setNoticeImageUrl, setNoticeMediaType, setNoticeTarget, setNoticeTargetId, setNoticeButtons,
    setIsSendingNotice, setAuditResults, setAuditLoading,
    setAdminSelectedUserId, setAdminActiveTab, toast,
  });

  useEffect(() => {
    // Tab switch effect handled via CSS entrance animations
  }, [activeTab, adminActiveTab, loading]);

  const channel = data?.channel;

  const userTabs: Tab[] = BASE_TABS;

  if (authState === 'error') {
    return <AuthErrorScreen authError={authError} />;
  }

  if (loading || (!data && !adminData)) {
    return <LoadingScreen authState={authState} />;
  }

  const user = data?.user;
  const displayName = fullName(tgUser?.first_name, tgUser?.last_name)
    || fullName(user?.first_name, user?.last_name) || 'Administrador';
  const avatarUrl = tgUser?.photo_url || user?.photo_url;
  const initials = displayName[0]?.toUpperCase() || '?';

  if (!isAdmin && showTemplatesModal) {
    return <TemplatesPage setShowTemplatesModal={setShowTemplatesModal} toast={toast} />;
  }

  if (!isAdmin && showSchedulesModal) {
    return (
      <SchedulesPage setShowSchedulesModal={setShowSchedulesModal}>
        <ScheduleTab />
      </SchedulesPage>
    );
  }

  // ── Admin: use new CRM layout ──
  if (isAdmin && adminData) {
    return (
      <AdminLayout
        activeTab={adminActiveTab}
        onTabChange={(id) => setAdminActiveTab(id)}
        adminName={displayName}
        adminAvatar={avatarUrl}
        users={adminData.users || []}
        channels={adminData.channels || []}
      >
        <Suspense fallback={<div className="p-8 text-center text-xs text-muted-foreground animate-pulse">Carregando painel administrativo...</div>}>
          <AdminDashboardPanel
            adminData={adminData}
            activeTab={adminActiveTab}
            navigateToChannel={navigateToChannel}
            selectedUserId={adminSelectedUserId}
            onSelectUser={onSelectAdminUser}
            onOpenUserDetail={openAdminUserDetail}
            onMessageUser={openSupportNoticeForUser}
            noticeMessage={noticeMessage}
            setNoticeMessage={setNoticeMessage}
            noticeImageUrl={noticeImageUrl}
            setNoticeImageUrl={setNoticeImageUrl}
            noticeMediaType={noticeMediaType}
            setNoticeMediaType={setNoticeMediaType}
            noticeTarget={noticeTarget}
            setNoticeTarget={setNoticeTarget}
            noticeTargetId={noticeTargetId}
            setNoticeTargetId={setNoticeTargetId}
            noticeButtons={noticeButtons}
            handleAddNoticeButton={handleAddNoticeButton}
            updateNoticeButton={updateNoticeButton}
            removeNoticeButton={removeNoticeButton}
            handleSendNotice={handleSendNotice}
            isSendingNotice={isSendingNotice}
            auditResults={auditResults}
            setAuditResults={setAuditResults}
            auditLoading={auditLoading}
            handleRunAudit={handleRunAudit}
            initialLogsChannelId={initialLogsChannelId}
            toast={toast}
          />
        </Suspense>
      </AdminLayout>
    );
  }

  return (
    <div className={`app-layout ${isAdmin ? 'admin-layout' : ''} ${!isChannels && !isAdmin ? 'channel-dashboard' : ''}`}>
      <div className={isAdmin ? 'app-main' : 'w-full flex flex-col min-h-screen'}>
        <DashboardTopBar setShowSideMenu={setShowSideMenu} data={data} />

        <div className="main-content">
          {isAdmin && adminData && (
            <div className="tab-content-wrapper">
              <AdminDashboardPanel
                adminData={adminData}
                activeTab={adminActiveTab}
                navigateToChannel={navigateToChannel}
                selectedUserId={adminSelectedUserId}
                onSelectUser={onSelectAdminUser}
                onOpenUserDetail={openAdminUserDetail}
                onMessageUser={openSupportNoticeForUser}
                noticeMessage={noticeMessage}
                setNoticeMessage={setNoticeMessage}
                noticeImageUrl={noticeImageUrl}
                setNoticeImageUrl={setNoticeImageUrl}
                noticeMediaType={noticeMediaType}
                setNoticeMediaType={setNoticeMediaType}
                noticeTarget={noticeTarget}
                setNoticeTarget={setNoticeTarget}
                noticeTargetId={noticeTargetId}
                setNoticeTargetId={setNoticeTargetId}
                noticeButtons={noticeButtons}
                handleAddNoticeButton={handleAddNoticeButton}
                updateNoticeButton={updateNoticeButton}
                removeNoticeButton={removeNoticeButton}
                handleSendNotice={handleSendNotice}
                isSendingNotice={isSendingNotice}
                auditResults={auditResults}
                setAuditResults={setAuditResults}
                auditLoading={auditLoading}
                handleRunAudit={handleRunAudit}
                initialLogsChannelId={initialLogsChannelId}
                toast={toast}
              />
            </div>
          )}

          {(!isAdmin && (!channel || isChannelsRoute())) && (
            <ChannelsHome
              isChannels={isChannels}
              channel={channel}
              user={user}
              displayName={displayName}
              avatarUrl={avatarUrl}
              getGreeting={getGreeting}
              getGreetingIcon={getGreetingIcon}
              setShowTemplatesModal={setShowTemplatesModal}
              setShowSchedulesModal={setShowSchedulesModal}
              navigateToChannel={navigateToChannel}
            />
          )}

          {!isChannels && !isAdmin && activeTab === 'geral' && channel && (
            <div className="tab-content-wrapper">
              <DashboardInicioTab
                channel={channel}
                getGreeting={getGreeting}
                getGreetingIcon={getGreetingIcon}
                handleDisconnect={handleDisconnect}
                showDisconnect={showDisconnect}
                setShowDisconnect={setShowDisconnect}
                isDisconnecting={isDisconnecting}
                confirmDisconnect={confirmDisconnect}
                showDisconnectSuccess={showDisconnectSuccess}
              />
            </div>
          )}

          {!isChannels && !isAdmin && activeTab === 'legendas' && channel && (
            <LegendasTab
              channel={channel}
              handleUpdateCaption={handleUpdateCaption}
              handleUpdateNewPack={handleUpdateNewPack}
              handleUpdateReactions={handleUpdateReactions}
              toast={toast}
            />
          )}

          {!isChannels && !isAdmin && activeTab === 'botoes' && channel && (
            <ButtonGrid
              buttons={channel.buttons}
              reactions={channel.reactions}
              reactionPosition={channel.reactionPosition}
              channelId={channel.id}
              onAdd={handleAddButton}
              onDelete={handleDeleteButton}
              onEdit={handleEditButton}
              onMove={handleMoveButton}
              onMoveReactions={handleMoveReactions}
            />
          )}

          {!isChannels && !isAdmin && activeTab === 'agendamentos' && channel && (
            <div className="tab-content-wrapper">
              <Suspense fallback={<div className="p-8 text-center text-xs text-muted-foreground animate-pulse">Carregando agendamentos...</div>}>
                <ScheduleTab channelId={channel.id} />
              </Suspense>
            </div>
          )}

          {!isChannels && !isAdmin && activeTab === 'permissoes' && channel && (
            <PermissionsTab
              channel={channel}
              handleMsgPerm={handleMsgPerm}
              handleBtnPerm={handleBtnPerm}
              handleDynamicLinks={handleDynamicLinks}
            />
          )}
        </div>
      </div>
      
      {!isChannels && !isAdmin && (
        <TabBar tabs={userTabs} activeTab={activeTab} onTabChange={setActiveTab} />
      )}

      <SideMenu
        isOpen={showSideMenu}
        onClose={() => setShowSideMenu(false)}
        avatarUrl={avatarUrl}
        displayName={displayName}
        userId={tgUser?.id || user?.id || 0}
        channelsCount={user?.channels?.length || 0}
        onOpenTemplates={() => setShowTemplatesModal(true)}
        onOpenSchedules={() => setShowSchedulesModal(true)}
        onNavigateChannels={() => { window.location.href = '/me/channels'; }}
        theme={theme}
        toggleTheme={toggleTheme}
      />
    </div>
  );
});

export default function App() {
  return (
    <ToastProvider>
      <ErrorBoundary>
        <DashboardContent />
      </ErrorBoundary>
    </ToastProvider>
  );
}
