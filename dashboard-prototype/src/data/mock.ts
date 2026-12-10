// Dados fictícios para o protótipo — nenhum dado real, nenhuma chamada de API.

export type Role = 'user' | 'admin' | 'owner';

export interface MockUser {
  userId: number;
  firstName: string;
  username?: string;
  role: Role;
  isBlacklisted: boolean;
  isContributor: boolean;
  channelsCount: number;
  createdAt: string;
}

export interface ChannelSummary {
  channelId: number;
  title: string;
  username?: string;
  inviteUrl?: string;
  ownerId: number;
  createdAt: string;
  updatedAt: string;
}

export interface ChannelButton {
  id: string;
  label: string;
  url: string;
  style?: string;
  row: number;
  col: number;
}

export interface MessagePermissions {
  linkPreview: boolean;
  message: boolean;
  audio: boolean;
  video: boolean;
  photo: boolean;
  document: boolean;
  sticker: boolean;
  gif: boolean;
  reactions: boolean;
}

export interface ButtonPermissions {
  message: boolean;
  audio: boolean;
  video: boolean;
  photo: boolean;
  document: boolean;
  sticker: boolean;
  gif: boolean;
}

export interface ChannelDetail extends ChannelSummary {
  dynamicLinks: boolean;
  nativeReactionsEnabled: boolean;
  defaultCaption: { text: string; linkPreview: boolean };
  buttons: ChannelButton[];
  customCaptions: { code: string; text: string; linkPreview: boolean }[];
  messagePermissions: MessagePermissions;
  buttonPermissions: ButtonPermissions;
}

export interface BroadcastJob {
  id: string;
  audience: 'users' | 'channels' | 'single';
  status: 'queued' | 'sending' | 'done' | 'canceled';
  total: number;
  sent: number;
  failed: number;
  skipped: number;
  text: string;
  createdAt: string;
}

export const mockUsers: MockUser[] = [
  { userId: 123456789, firstName: 'Ana Souza', username: 'aninha', role: 'owner', isBlacklisted: false, isContributor: true, channelsCount: 2, createdAt: '2026-01-15T10:22:00Z' },
  { userId: 987654321, firstName: 'João Prado', username: 'joaoprado', role: 'admin', isBlacklisted: false, isContributor: false, channelsCount: 1, createdAt: '2026-03-02T14:05:00Z' },
  { userId: 555444333, firstName: 'Maria Clara', username: 'mariaclara', role: 'user', isBlacklisted: false, isContributor: true, channelsCount: 1, createdAt: '2026-05-20T09:41:00Z' },
  { userId: 111222333, firstName: 'Pedro Alves', username: 'pedroalves', role: 'user', isBlacklisted: true, isContributor: false, channelsCount: 0, createdAt: '2026-08-11T19:30:00Z' },
];

export const initialChannels: ChannelSummary[] = [
  {
    channelId: -1001234567890,
    title: 'Anime Legends',
    username: 'animelegends',
    inviteUrl: 'https://t.me/animelegends',
    ownerId: 123456789,
    createdAt: '2026-02-10T14:00:00Z',
    updatedAt: '2026-12-05T19:30:00Z',
  },
  {
    channelId: -1009876543210,
    title: 'Tech Daily',
    username: 'techdaily',
    inviteUrl: 'https://t.me/techdaily',
    ownerId: 123456789,
    createdAt: '2026-04-18T11:12:00Z',
    updatedAt: '2026-12-01T08:20:00Z',
  },
  {
    channelId: -1005556667778,
    title: 'Receitas da Ana',
    username: 'receitasdaana',
    inviteUrl: 'https://t.me/receitasdaana',
    ownerId: 123456789,
    createdAt: '2026-09-03T16:45:00Z',
    updatedAt: '2026-11-28T21:10:00Z',
  },
];

const allMessagePerms: MessagePermissions = {
  linkPreview: true,
  message: true,
  audio: true,
  video: true,
  photo: true,
  document: true,
  sticker: true,
  gif: true,
  reactions: true,
};

const allButtonPerms: ButtonPermissions = {
  message: true,
  audio: false,
  video: true,
  photo: true,
  document: true,
  sticker: false,
  gif: true,
};

export function detailFor(ch: ChannelSummary): ChannelDetail {
  if (ch.channelId === -1001234567890) {
    return {
      ...ch,
      dynamicLinks: true,
      nativeReactionsEnabled: true,
      defaultCaption: {
        text: 'Novo episódio disponível!\n\nEntre para o canal e ative as notificações para não perder nenhum lançamento.',
        linkPreview: true,
      },
      buttons: [
        { id: 'btn-1', label: 'Assistir agora', url: 'https://t.me/animelegends', style: 'success', row: 0, col: 0 },
        { id: 'btn-2', label: 'Comunidade', url: 'https://t.me/animelegends', row: 0, col: 1 },
        { id: 'btn-3', label: 'Catalogo completo', url: 'https://t.me/animelegends/catalogo', row: 1, col: 0 },
      ],
      customCaptions: [
        { code: 'anime', text: 'Pack de anime atualizado. Aproveite!', linkPreview: false },
        { code: 'filme', text: 'Filme novo no canal. Boa sessão!', linkPreview: true },
      ],
      messagePermissions: { ...allMessagePerms },
      buttonPermissions: { ...allButtonPerms },
    };
  }

  return {
    ...ch,
    dynamicLinks: ch.channelId === -1009876543210,
    nativeReactionsEnabled: false,
    defaultCaption: {
      text: `Bem-vindo ao ${ch.title}! Aqui você encontra as novidades selecionadas pela nossa equipe.`,
      linkPreview: true,
    },
    buttons: [
      { id: `btn-${ch.channelId}`, label: ch.title, url: ch.inviteUrl ?? 'https://t.me', row: 0, col: 0 },
    ],
    customCaptions: [],
    messagePermissions: { ...allMessagePerms },
    buttonPermissions: { ...allButtonPerms },
  };
}

export const initialBroadcasts: BroadcastJob[] = [
  {
    id: '9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d',
    audience: 'channels',
    status: 'done',
    total: 3,
    sent: 3,
    failed: 0,
    skipped: 0,
    text: 'Novidade: novo episódio já está no ar!',
    createdAt: '2026-12-10T17:59:00Z',
  },
  {
    id: '7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c',
    audience: 'users',
    status: 'sending',
    total: 128,
    sent: 74,
    failed: 2,
    skipped: 0,
    text: 'Manutenção programada neste sábado às 02:00.',
    createdAt: '2026-12-10T18:30:00Z',
  },
];

export const mockSettings = [
  { key: 'maintenance', value: false },
  { key: 'subscription.base_price', value: 80 },
  { key: 'logs.retention_days', value: 30 },
  { key: 'captions.global_default', value: 'Legendas inteligentes para os seus posts' },
];
