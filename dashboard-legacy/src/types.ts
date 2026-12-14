/**
 * Tipos do dashboard.
 *
 * Os tipos da API vêm de types.generated.ts, gerado do OpenAPI
 * (internal/api/openapi.yaml) via `npm run gen:types` — não duplique
 * shape de API aqui à mão. Neste arquivo ficam só:
 *  - aliases diretos dos tipos gerados equivalentes;
 *  - composites do cliente derivados dos gerados (Channel/User/Caption/
 *    Permission fundem o DTO enxuto do usuário com o DTO completo do
 *    admin, que é como as telas consomem; o mock também usa esse shape);
 *  - o que não vem da API (Telegram WebApp, filtros de query).
 */
import type {
  AuditResult as GeneratedAuditResult,
  Button,
  ButtonsPermission,
  CaptionTemplateDetail,
  ChannelDTO,
  ChannelEventListResult,
  CustomCaptionDTO,
  DefaultCaptionDTO,
  MessagePermission,
  PermissionDTO,
  User as GeneratedUser,
  UserCaptionTemplate as GeneratedUserCaptionTemplate,
} from './types.generated';

export type {
  AdminOverview,
  BulkDeleteResult,
  Button,
  ButtonDTO,
  CaptionTemplateDetail,
  CaptionTemplateListItem,
  CaptionTemplateSaved,
  ChannelDTO,
  ChannelEvent,
  ChannelEventListResult,
  ChannelWithOwner,
  CustomCaptionDTO,
  DefaultCaptionDTO,
  EmojiHistory,
  ErrorResponse,
  HealthStatus,
  LayoutTotal,
  LoginData,
  LogsDeleted,
  MediaError,
  MessageData,
  PermissionDTO,
  PingResponse,
  PostBuilderButton,
  PostBuilderState,
  ReadinessStatus,
  RowsAffected,
  ScheduledPost,
  SeparatorInfo,
  ServerConfig,
  UserDTO,
  UserLookupDTO,
  UserPostTemplate,
} from './types.generated';

/** Permissão como as telas consomem: PermissionDTO + ids do shape completo (mock/admin). */
export type Permission = PermissionDTO &
  Partial<MessagePermission> &
  Partial<ButtonsPermission>;

/** Legenda padrão como as telas consomem: DefaultCaptionDTO + campos do shape completo. */
export type Caption = Omit<DefaultCaptionDTO, 'messagePermission' | 'buttonsPermission'> & {
  messagePermission: Permission;
  buttonsPermission: Permission;
  entities?: string;
  useEntities?: boolean;
  ownerChannelId?: number;
  updated_at?: string;
};

export type CustomCaption = Omit<CustomCaptionDTO, 'buttons'> & {
  buttons?: Button[];
};

/**
 * Canal como as telas consomem. A API tem dois shapes (ChannelDTO no
 * fluxo do usuário, Channel completo no admin); este composite derivado
 * do ChannelDTO é o denominador comum que os componentes esperam.
 */
export type Channel = Omit<
  ChannelDTO,
  'defaultCaption' | 'buttons' | 'customCaptions' | 'newPackMessagePosition' | 'nativeReactionMode'
> & {
  newPackMessagePosition: 'above' | 'below';
  nativeReactionMode: 'fixed' | 'random';
  defaultCaption: Caption;
  buttons: Button[];
  customCaptions: CustomCaption[];
};

/** Usuário como as telas consomem (channels no shape composite; null no mock). */
export type User = Omit<GeneratedUser, 'channels' | 'features'> & {
  features?: string;
  channels: Channel[] | null;
};

export type AuditResult = Omit<GeneratedAuditResult, 'channels'> & {
  channels: Channel[];
};

/** CaptionTemplate das telas = detalhe gerado (lista tem o mesmo shape). */
export type CaptionTemplate = CaptionTemplateDetail;

export type UserCaptionTemplate = Omit<GeneratedUserCaptionTemplate, 'buttons'> & {
  buttons: Button[];
  reactionPosition?: number;
};

/** Resposta de GET /api/admin/logs (envelope já desembrulhado no client). */
export type AdminLogsResponse = ChannelEventListResult;

/* ===== Composites do cliente (não são shape único da API) ===== */

export interface AdminDashboardData {
  success: boolean;
  users: User[];
  channels: Channel[];
}

export interface DashboardData {
  channel: Channel;
  user: User;
}

/* ===== Filtros de query (não vêm da API) ===== */

export interface AdminLogsFilters {
  channelId?: string;
  ownerId?: string;
  actorId?: string;
  source?: string;
  eventType?: string;
  status?: string;
  sessionId?: string;
  q?: string;
  dateFrom?: string;
  dateTo?: string;
  limit?: number;
  offset?: number;
}

/* ===== Telegram WebApp ===== */
export interface TelegramUser {
  id: number;
  first_name: string;
  last_name?: string;
  username?: string;
  photo_url?: string;
  language_code?: string;
}

declare global {
  interface Window {
    Telegram?: {
      WebApp: {
        ready: () => void;
        expand: () => void;
        close: () => void;
        colorScheme: 'light' | 'dark';
        themeParams: Record<string, string | undefined>;
        initData: string;
        initDataUnsafe: {
          query_id?: string;
          user?: TelegramUser;
          auth_date?: string | number;
          hash?: string;
        };
        viewportHeight: number;
        viewportStableHeight: number;
        isExpanded: boolean;
        headerColor: string;
        backgroundColor: string;
        showConfirm: (message: string, callback: (ok: boolean) => void) => void;
        showPopup: (params: { title?: string; message: string; buttons?: { type?: string; text: string; id?: string }[] }, callback?: (buttonId: string) => void) => void;
        setHeaderColor: (color: string) => void;
        setBackgroundColor: (color: string) => void;
        BackButton: {
          isVisible: boolean;
          show: () => void;
          hide: () => void;
          onClick: (callback: () => void) => void;
          offClick: (callback: () => void) => void;
        };
        CloudStorage: {
          setItem: (key: string, value: string, callback?: (error: Error | null, success?: boolean) => void) => void;
          getItem: (key: string, callback: (error: Error | null, value?: string) => void) => void;
          removeItem: (key: string, callback?: (error: Error | null, success?: boolean) => void) => void;
          getKeys: (callback: (error: Error | null, keys?: string[]) => void) => void;
        };
      };
    };
  }
}
