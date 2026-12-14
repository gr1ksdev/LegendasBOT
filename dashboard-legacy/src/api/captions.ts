import { Permission, CaptionTemplate } from '../types';
import { apiFetch } from './client';

export const updateDefaultCaption = async (channelId: number, caption: string) => {
    return apiFetch(`/api/channel/${channelId}/caption`, {
        method: 'PUT',
        body: JSON.stringify({ caption }),
    });
};

export const updateNewPackCaption = async (channelId: number, payload: {
    newPackCaption: string;
    newPackMessageButtons?: boolean;
    newPackStickerButtons?: boolean;
    newPackMessagePosition?: 'above' | 'below';
    newPackReplyToSticker?: boolean;
}) => {
    return apiFetch(`/api/channel/${channelId}/newpackcaption`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    });
};

export const updateReactions = async (channelId: number, reactions: string) => {
    return apiFetch(`/api/channel/${channelId}/reactions`, {
        method: 'PUT',
        body: JSON.stringify({ reactions }),
    });
};

export const updateReactionsActive = async (channelId: number, active: boolean) => {
    return apiFetch(`/api/channel/${channelId}/reactions/active`, {
        method: 'PUT',
        body: JSON.stringify({ active }),
    });
};

export const updateReactionPosition = async (channelId: number, reactionPosition: number) => {
    return apiFetch(`/api/channel/${channelId}/reactions/position`, {
        method: 'PUT',
        body: JSON.stringify({ reactionPosition }),
    });
};

export const updateNativeReactions = async (channelId: number, nativeReactions: string) => {
    return apiFetch(`/api/channel/${channelId}/native-reactions`, {
        method: 'PUT',
        body: JSON.stringify({ nativeReactions }),
    });
};

export const updateNativeReactionMode = async (channelId: number, mode: string) => {
    return apiFetch(`/api/channel/${channelId}/native-reactions/mode`, {
        method: 'PUT',
        body: JSON.stringify({ mode }),
    });
};

export const updateNativeReactionsEnabled = async (channelId: number, enabled: boolean) => {
    return apiFetch(`/api/channel/${channelId}/native-reactions/enabled`, {
        method: 'PUT',
        body: JSON.stringify({ enabled }),
    });
};

export const updateDynamicLinks = async (channelId: number, settings: {
    dynamicLinks: boolean;
    dlBotButtons: boolean;
    dlBotCaptions: boolean;
    dlBotReactions: boolean;
}) => {
    return apiFetch(`/api/channel/${channelId}/dynamic-links`, {
        method: 'PUT',
        body: JSON.stringify(settings),
    });
};

export const updateMessagePermission = async (channelId: number, perms: Permission) => {
    const payload = {
        linkPreview: Boolean(perms.linkPreview),
        message: Boolean(perms.message),
        audio: Boolean(perms.audio),
        video: Boolean(perms.video),
        photo: Boolean(perms.photo),
        document: Boolean(perms.document),
        sticker: Boolean(perms.sticker),
        gif: Boolean(perms.gif),
        reactions: Boolean(perms.reactions),
    };
    return apiFetch(`/api/channel/${channelId}/caption/permissions`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    });
};

export const updateButtonsPermission = async (channelId: number, perms: Permission) => {
    const payload = {
        message: Boolean(perms.message),
        audio: Boolean(perms.audio),
        video: Boolean(perms.video),
        photo: Boolean(perms.photo),
        document: Boolean(perms.document),
        sticker: Boolean(perms.sticker),
        gif: Boolean(perms.gif),
    };
    return apiFetch(`/api/channel/${channelId}/buttons/permissions`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    });
};

/* ===== Custom Captions API ===== */

export const createCustomCaption = async (channelId: number, data: { code: string; caption: string; linkPreview?: boolean }): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions`, {
        method: 'POST',
        body: JSON.stringify(data),
    });
    return response?.data;
};

export const updateCustomCaption = async (channelId: number, captionId: string, data: { code: string; caption: string; linkPreview?: boolean }): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}`, {
        method: 'PUT',
        body: JSON.stringify(data),
    });
    return response?.data;
};

export const deleteCustomCaption = async (channelId: number, captionId: string): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}`, {
        method: 'DELETE',
    });
    return response?.data;
};

export const createCustomCaptionButton = async (channelId: number, captionId: string, data: { nameButton: string; buttonUrl?: string }): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}/buttons`, {
        method: 'POST',
        body: JSON.stringify(data),
    });
    return response?.data;
};

export const updateCustomCaptionButton = async (channelId: number, captionId: string, buttonId: string, data: { nameButton: string; buttonUrl?: string }): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}/buttons/${buttonId}`, {
        method: 'PUT',
        body: JSON.stringify(data),
    });
    return response?.data;
};

export const deleteCustomCaptionButton = async (channelId: number, captionId: string, buttonId: string): Promise<any> => {
    return apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}/buttons/${buttonId}`, {
        method: 'DELETE',
    });
};

export const updateCustomCaptionLayout = async (channelId: number, captionId: string, layout: { buttonId: string }[][]): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/custom-captions/${captionId}/layout`, {
        method: 'PUT',
        body: JSON.stringify({ layout }),
    });
    return response?.data;
};

/* ===== Caption Template API ===== */

export const listCaptionTemplates = async (channelId: number): Promise<CaptionTemplate[]> => {
    const response = await apiFetch(`/api/channel/${channelId}/caption-templates`, { method: 'GET' });
    return response?.data || [];
};

export const saveCaptionTemplate = async (channelId: number, name: string): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/caption-templates`, {
        method: 'POST',
        body: JSON.stringify({ name }),
    });
    return response?.data;
};

export const getCaptionTemplate = async (channelId: number, templateId: string): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/caption-templates/${templateId}`, { method: 'GET' });
    return response?.data;
};

export const applyCaptionTemplate = async (channelId: number, templateId: string): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/caption-templates/${templateId}/apply`, { method: 'POST' });
    return response?.data;
};

export const deleteCaptionTemplate = async (channelId: number, templateId: string): Promise<any> => {
    const response = await apiFetch(`/api/channel/${channelId}/caption-templates/${templateId}`, { method: 'DELETE' });
    return response?.data;
};
