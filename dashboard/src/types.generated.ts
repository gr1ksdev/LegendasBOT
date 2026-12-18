// GERADO AUTOMATICAMENTE de internal/api/openapi.yaml — NÃO EDITE À MÃO.
// Regenerar: npm run gen:types (na pasta dashboard).
// O teste internal/typesgen falha se este arquivo sair de sincronia com o spec.

/** Envelope de erro (types.NewErrorResponse / middleware). `data` nunca vem em erro. */
export interface ErrorResponse {
  success: boolean;
  message: string;
}

export interface HealthStatus {
  status: 'ok';
}

export interface ReadinessStatus {
  status: 'ok' | 'unavailable';
  database: 'up' | 'down';
  redis: 'up' | 'down';
}

export interface PingResponse {
  ping: string;
}

export interface EmojiHistory {
  ids: string[];
}

/** Erro fora do envelope (media-proxy). */
export interface MediaError {
  error: string;
}

export interface RowsAffected {
  rows_affected: number;
}

export interface LayoutTotal {
  total: number;
}

export interface MessageData {
  message: string;
}

/** Sem binding required no Go; divergência com o initData retorna 403. */
export interface LoginRequest {
  userID?: number;
}

export interface LoginData {
  role: 'user' | 'admin' | 'owner';
  isBlacklisted: boolean;
  first_name?: string;
  last_name?: string;
  username?: string;
  photo_url?: string;
}

export interface TransferChannelRequest {
  newOwnerId: number;
  channelId: number;
}

export interface UserCaptionTemplateRequest {
  code: string;
  caption?: string;
  reactions?: string;
}

/** Mesmo corpo para botões de canal, custom caption e template de usuário. */
export interface ButtonCreateRequest {
  nameButton: string;
  buttonUrl?: string;
  style?: string;
}

/** Escolhas do compositor da janela do "+": texto, legenda/botões do canal, botões extras só desse post e reações/vote editáveis. */
export interface PublishPostRequest {
  text?: string;
  /** Liga/desliga combinado de legenda + botões do canal. */
  useChannelCaptionButtons?: boolean;
  /** Refinamento opcional do combinado (só a legenda do canal). */
  useChannelCaption?: boolean;
  /** Refinamento opcional do combinado (só os botões do canal). */
  useChannelButtons?: boolean;
  extraButtons?: ExtraButtonRequest[];
  reactionsEnabled?: boolean;
  reactions?: string[];
  schedule?: PostScheduleRequest;
}

/** Botão extra só desse post. row é a linha do teclado entre os extras (0-based; mesmo row = lado a lado, na ordem do array; ausente = linha própria). Destino aceita URL http/https, t.me ou @username (mín. 5 caracteres, convertido para https://t.me/username). text/url são aliases aceitos de nameButton/buttonUrl. */
export interface ExtraButtonRequest {
  nameButton?: string;
  text?: string;
  buttonUrl?: string;
  url?: string;
  style?: string;
  row?: number;
}

/** Bloco schedule de POST /post/schedule: once usa scheduledAt (RFC3339), daily usa scheduleTime (HH:MM America/Sao_Paulo), weekly usa scheduleTime + weekday (0=domingo). */
export interface PostScheduleRequest {
  type: 'once' | 'daily' | 'weekly';
  scheduledAt?: string;
  scheduleTime?: string;
  weekday?: number;
}

export interface PublishPostBuilder {
  sessionId: string;
  /** Código inline pronto, ex.: "@bot pb d0123abcde". */
  code: string;
}

export interface PublishPost {
  channelId: number;
  messageId: number;
}

export interface ButtonLayoutItem {
  buttonId: string;
  positionX?: number;
  positionY?: number;
}

/** Grade de botões: linhas de itens {buttonId}. */
export interface UpdateLayoutRequest {
  layout: ButtonLayoutItem[][];
}

export interface UpdateCustomCaptionLayoutRequest {
  layout: ButtonLayoutItem[][];
}

export interface SaveTemplateRequest {
  name: string;
}

export interface CreateScheduleRequest {
  channelId: number;
  scheduleType: 'once' | 'daily' | 'weekly' | 'queue' | 'interval';
  scheduleTime?: string;
  scheduledAt?: string;
  scheduleDays?: number[];
  repeatUntil?: string;
  intervalMin?: number;
  windowStart?: string;
  windowEnd?: string;
  /** Ignorado no servidor (grupo forçado para o estável do dono+canal); aceito por compatibilidade. */
  queueGroupId?: string;
  /** Posição na fila (tipo queue); 0/omitida entra no fim, ocupada é 409. */
  queuePosition?: number;
  loopQueue?: boolean;
  pinMessage?: boolean;
  autoDeleteMin?: number;
}

export interface UpdateScheduleStatusRequest {
  status: 'paused' | 'pending' | 'cancelled';
}

/** Edição parcial: scheduleType once/daily/weekly/interval com scheduledAt, scheduleTime, weekday/scheduleDays ou intervalMin/windowStart/windowEnd recalcula o próximo disparo; nextRunAt sozinho só move o próximo disparo (histórico). Responde o ScheduledPost atualizado em data. */
export interface EditScheduleRequest {
  scheduleType?: 'once' | 'daily' | 'weekly' | 'queue' | 'interval';
  scheduledAt?: string;
  weekday?: number;
  scheduleDays?: number[];
  nextRunAt?: string;
  scheduleTime?: string;
  intervalMin?: number | null;
  windowStart?: string | null;
  windowEnd?: string | null;
  pinMessage?: boolean | null;
  autoDeleteMin?: number | null;
}

export interface CaptionDefaultUpdateRequest {
  caption: string;
}

/** Texto efetivo: newPackCaption se preenchido, senão caption. */
export interface NewPackCaptionUpdateRequest {
  caption?: string;
  newPackCaption?: string;
  newPackMessageButtons?: boolean | null;
  newPackStickerButtons?: boolean | null;
  /** Sem validação no servidor; dashboard usa above/below. */
  newPackMessagePosition?: string | null;
  newPackReplyToSticker?: boolean | null;
}

export interface ReactionsUpdateRequest {
  reactions?: string;
}

export interface ReactionPositionUpdateRequest {
  reactionPosition?: number;
}

export interface NativeReactionsUpdateRequest {
  nativeReactions?: string;
}

/** Sem enum validado no servidor (default do model: random). */
export interface NativeReactionModeRequest {
  mode: string;
}

export interface NativeReactionsEnabledRequest {
  enabled?: boolean;
}

export interface ReactionsActiveRequest {
  active?: boolean;
}

export interface DynamicLinksRequest {
  dynamicLinks?: boolean;
  dlBotButtons?: boolean;
  dlBotCaptions?: boolean;
  dlBotReactions?: boolean;
}

export interface UpdateMessagePermissionRequest {
  linkPreview: boolean | null;
  message: boolean | null;
  audio: boolean | null;
  video: boolean | null;
  photo: boolean | null;
  document: boolean | null;
  sticker: boolean | null;
  gif: boolean | null;
  reactions: boolean | null;
}

export interface UpdateButtonsPermissionRequest {
  message: boolean | null;
  audio: boolean | null;
  video: boolean | null;
  photo: boolean | null;
  document: boolean | null;
  sticker: boolean | null;
  gif: boolean | null;
}

export interface CreateCustomCaptionRequest {
  code: string;
  caption: string;
  linkPreview?: boolean;
}

export interface UpdateSeparatorRequest {
  /** Vazio vira custom_emoji. */
  type?: 'sticker' | 'custom_emoji';
  emojiText?: string;
  emojiId?: string;
  /** String com JSON array de entities {type: custom_emoji, offset, length, emoji_id}; validado se preenchido. */
  emojiEntitiesJSON?: string;
}

export interface NoticeButton {
  text?: string;
  type?: string;
  value?: string;
}

export interface NoticeRequest {
  message?: string;
  /** Alvo desconhecido é rejeitado com 400 antes de enfileirar. */
  target?: 'single' | 'user_ids' | 'channel_ids' | 'users' | 'channels' | 'all';
  targetId?: number;
  targetIds?: number[];
  imageUrl?: string;
  /** Com upload multipart o tipo real vem do arquivo e este campo é ignorado. */
  mediaType?: 'photo' | 'video' | 'animation' | 'document';
  /** Exclusão automática após o envio (0 = não excluir). Com usuários no alcance o teto é 2820 (47h, margem das 48h do Telegram no privado); acima disso só target channels/channel_ids com canais registrados, senão 400. */
  deleteAfterMinutes?: number;
  buttons?: NoticeButton[];
}

export interface AlertConfig {
  enabledErrosSeguidos?: boolean;
  enabledBotRemovido?: boolean;
  enabledDeadLetter?: boolean;
  enabledCanalParado?: boolean;
  enabledBroadcastFalhas?: boolean;
  limiarErros?: number;
  /** Limiar absoluto de falhas FINAIS de broadcast (failed+unreachable) p/ alertar; 0/ausente usa o default 10 */
  limiarBroadcastFalhas?: number;
  /** Percentual mínimo de falhas finais sobre os concluídos p/ alertar; 0/ausente usa o default 20 */
  limiarBroadcastPercentual?: number;
  limiarMinutos?: number;
  silencioMinutos?: number;
  resumoDiario?: boolean;
  /** Horário do resumo diário (HH:MM, America/Sao_Paulo) */
  resumoHorario?: string;
}

export interface UpdateConfigRequest {
  /** Grafia real do campo no código (sem o segundo 'n'). */
  maintence?: boolean;
  forceJoin?: boolean;
  globalDefaultCaption?: string;
  globalNewPackCaption?: string;
  fixedPostBuilderEnabled?: boolean;
  /** Vazio vira 'legendasbot'; sem espaços nem '/'. */
  fixedPostBuilderKey?: string;
  /** String JSON de um PostBuilderState; obrigatória se fixedPostBuilderEnabled. */
  fixedPostBuilderPayload?: string;
  logRetentionDays?: number;
  /** Ausente mantém o valor atual. */
  logsEnabled?: boolean | null;
}

/** channelIds vazio retorna 400. */
export interface BulkDeleteRequest {
  userId?: number;
  channelIds?: number[];
}

export interface UserDTO {
  id: number;
  first_name: string;
  last_name?: string;
  photo_url?: string;
  username: string;
  is_admin: boolean;
  is_blacklisted: boolean;
  isContribute: boolean;
  channels?: ChannelDTO[];
}

export interface UserLookupDTO {
  id: number;
  first_name: string;
  username: string;
}

export interface ChannelDTO {
  id: number;
  title: string;
  newPackCaption: string;
  newPackMessageButtons: boolean;
  newPackStickerButtons: boolean;
  newPackMessagePosition: string;
  newPackReplyToSticker: boolean;
  inviteUrl: string;
  ownerId: number;
  reactions: string;
  reactionPosition: number;
  dynamicLinks: boolean;
  dlBotButtons: boolean;
  dlBotCaptions: boolean;
  dlBotReactions: boolean;
  nativeReactionsEnabled: boolean;
  nativeReactions: string;
  nativeReactionMode: string;
  defaultCaption?: DefaultCaptionDTO;
  buttons?: ButtonDTO[];
  customCaptions?: CustomCaptionDTO[];
  created_at: string;
  updated_at: string;
}

export interface DefaultCaptionDTO {
  captionId: string;
  caption: string;
  messagePermission?: PermissionDTO;
  buttonsPermission?: PermissionDTO;
  created_at: string;
}

export interface PermissionDTO {
  linkPreview: boolean;
  message: boolean;
  audio: boolean;
  video: boolean;
  photo: boolean;
  document: boolean;
  sticker: boolean;
  gif: boolean;
  reactions?: boolean;
}

export interface ButtonDTO {
  buttonId: string;
  nameButton: string;
  buttonUrl: string;
  style?: string;
  positionX: number;
  positionY: number;
}

export interface CustomCaptionDTO {
  captionId: string;
  code: string;
  caption: string;
  linkPreview: boolean;
  buttons?: ButtonDTO[];
  created_at: string;
}

export interface ChannelWithOwner {
  user: UserDTO;
  channel: ChannelDTO;
}

/** DTO completo do usuário (admin/overview e admin/users); JSON legado preservado. */
export interface User {
  id: number;
  first_name: string;
  last_name?: string;
  photo_url?: string;
  username: string;
  is_admin: boolean;
  is_blacklisted: boolean;
  isContribute: boolean;
  features: string;
  channels: Channel[];
  created_at: string;
  updated_at: string;
}

/** DTO completo; JSON legado preservado (inclusive TokenVersion). */
export interface Channel {
  id: number;
  title: string;
  newPackCaption: string;
  newPackMessageButtons: boolean | null;
  newPackStickerButtons: boolean | null;
  newPackMessagePosition: string | null;
  newPackReplyToSticker: boolean | null;
  inviteUrl: string;
  ownerId: number;
  owner?: User;
  defaultCaption?: DefaultCaption;
  buttons: Button[] | null;
  separator?: Separator;
  customCaptions: CustomCaption[] | null;
  /** Sem tag JSON no model; serializa com o nome do campo Go. */
  TokenVersion: number;
  reactions: string;
  reactionPosition: number;
  dynamicLinks: boolean;
  dlBotButtons: boolean;
  dlBotCaptions: boolean;
  dlBotReactions: boolean;
  nativeReactionsEnabled: boolean;
  nativeReactions: string;
  nativeReactionMode: string;
  created_at: string;
  updated_at: string;
}

export interface DefaultCaption {
  captionId: string;
  caption: string;
  entities: string;
  useEntities: boolean;
  messagePermission?: MessagePermission;
  buttonsPermission?: ButtonsPermission;
  ownerChannelId: number;
  created_at: string;
  updated_at: string;
}

export interface MessagePermission {
  messagePermissionId: string;
  linkPreview: boolean;
  message: boolean;
  audio: boolean;
  video: boolean;
  photo: boolean;
  document: boolean;
  sticker: boolean;
  gif: boolean;
  reactions: boolean;
  ownerCaptionId: string;
  created_at: string;
  updated_at: string;
}

export interface ButtonsPermission {
  buttonsPermissionId: string;
  message: boolean;
  audio: boolean;
  video: boolean;
  photo: boolean;
  document: boolean;
  sticker: boolean;
  gif: boolean;
  ownerCaptionId: string;
  created_at: string;
  updated_at: string;
}

export interface Button {
  buttonId: string;
  nameButton: string;
  buttonUrl: string;
  style?: string;
  positionX: number;
  positionY: number;
  ownerChannelId: number;
  created_at: string;
  updated_at: string;
}

/** Separator aninhado no Channel; note emojiEntitiesJson (minúsculo) aqui, diferente do SeparatorInfo. */
export interface Separator {
  id: string;
  type: string;
  separatorId: string;
  separatorUrl: string;
  emojiText: string;
  emojiId: string;
  emojiEntitiesJson: string;
  ownerChannelId: number;
  created_at: string;
  updated_at: string;
}

/** DTO do GET separator (emojiEntitiesJSON maiúsculo). */
export interface SeparatorInfo {
  id: string;
  type: string;
  emojiText: string;
  emojiId: string;
  emojiEntitiesJSON: string;
  ownerChannelId: number;
}

export interface CustomCaption {
  captionId: string;
  code: string;
  caption: string;
  linkPreview: boolean;
  buttons: CustomCaptionButton[] | null;
  ownerChannelId: number;
  created_at: string;
  updated_at: string;
}

export interface CustomCaptionButton {
  buttonId: string;
  nameButton: string;
  buttonUrl: string;
  style?: string;
  positionX: number;
  positionY: number;
  ownerCaptionId: string;
  created_at: string;
  updated_at: string;
}

export interface UserCaptionTemplate {
  id: string;
  userId: number;
  code: string;
  caption: string;
  reactions: string;
  buttons: UserCaptionTemplateButton[] | null;
  createdAt: string;
  updatedAt: string;
}

export interface UserCaptionTemplateButton {
  buttonId: string;
  nameButton: string;
  buttonUrl: string;
  style?: string;
  positionX: number;
  positionY: number;
  ownerTemplateId: string;
}

export interface UserPostTemplate {
  id: string;
  ownerId: number;
  name: string;
  templateData: string;
  createdAt: string;
  updatedAt: string;
}

/** Datas formatadas como string '2006-01-02T15:04:05Z' no controller. */
export interface CaptionTemplateListItem {
  id: string;
  name: string;
  templateData: string;
  createdAt: string;
  updatedAt: string;
}

export interface CaptionTemplateSaved {
  id: string;
  name: string;
  templateData: string;
  createdAt: string;
}

export interface CaptionTemplateDetail {
  id: string;
  name: string;
  templateData: string;
  createdAt: string;
  updatedAt: string;
}

/** DTO completo do agendamento; JSON legado preservado. */
export interface ScheduledPost {
  id: string;
  ownerId: number;
  channelId: number;
  channelTitle: string;
  /** JSON do post: snapshot dashboard_post (janela do "+") ou PostBuilderState antigo. */
  postData: string;
  /** Trecho legível do post (texto/título/corpo) para a lista de agendamentos. */
  previewText: string;
  /** Nome original do arquivo de mídia do post agendado, quando houver (snapshot da dashboard). */
  mediaName?: string;
  /** Tipo da mídia do post agendado (photo, video, document, ...), quando houver. */
  mediaType?: string;
  /** Dia único do weekly (0=domingo), derivado de scheduleDays. */
  weekday?: number;
  scheduleType: string;
  scheduleTime: string;
  scheduledAt: string | null;
  /** JSON em string, ex.: '[1,3,5]'. */
  scheduleDays: string;
  nextRunAt: string;
  repeatUntil: string | null;
  intervalMin: number;
  windowStart: string;
  windowEnd: string;
  queueGroupId: string;
  queuePosition: number;
  loopQueue: boolean;
  pinMessage: boolean;
  autoDeleteMin: number;
  status: 'pending' | 'processing' | 'sent' | 'cancelled' | 'paused' | 'failed';
  processingAt?: string;
  sentAt: string | null;
  sentCount: number;
  lastError: string;
  retryCount: number;
  createdAt: string;
  updatedAt: string;
}

/** DTO completo da configuração; JSON legado preservado (inclusive maintence). */
export interface ServerConfig {
  id: number;
  maintence: boolean;
  forceJoin: boolean;
  globalDefaultCaption: string;
  globalNewPackCaption: string;
  fixedPostBuilderEnabled: boolean;
  fixedPostBuilderKey: string;
  fixedPostBuilderPayload: string;
  logRetentionDays: number;
  logsEnabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface ChannelEvent {
  id: string;
  channelId: number;
  channelTitle: string;
  ownerId: number;
  actorId: number;
  source: string;
  eventType: string;
  status: string;
  messageType: string;
  telegramMessageId: number;
  sessionId: string;
  errorMessage: string;
  metadata: string;
  created_at: string;
}

export interface ChannelEventListResult {
  events: ChannelEvent[];
  total: number;
  limit: number;
  offset: number;
}

export interface AuditResult {
  userId: number;
  firstName: string;
  channels: Channel[];
}

export interface AdminOverview {
  users: User[];
  channels: Channel[];
}

export interface BulkDeleteResult {
  deletedCount: number;
  failedIds?: number[];
}

export interface LogsDeleted {
  deleted: number;
  message: string;
}

export interface PostBuilderButton {
  text: string;
  url: string;
  style?: string;
  custom_emoji_id?: string;
}

/** Estado da sessão do PostBuilder (cache). */
export interface PostBuilderState {
  media_type: string;
  media_file_id: string;
  menu_message_id: number;
  prompt_message_id: number;
  title: string;
  body: string;
  footer: string;
  reactions: string;
  buttons: PostBuilderButton[] | null;
  step: string;
  template_session_id?: string;
  auto_delete_min?: number;
}

