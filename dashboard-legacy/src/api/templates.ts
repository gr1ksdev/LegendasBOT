import { UserCaptionTemplate, UserPostTemplate } from '../types';
import { apiFetch } from './client';

// User Post Templates
export async function listUserPostTemplates(): Promise<any[]> {
  return await apiFetch('/api/me/post-templates');
}

export async function deleteUserPostTemplate(id: string) {
  return await apiFetch(`/api/me/post-templates/${id}`, { method: 'DELETE' });
};

/* ===== User Caption Template API ===== */

export const listUserCaptionTemplates = async (): Promise<UserCaptionTemplate[]> => {
    const response = await apiFetch('/api/me/templates', { method: 'GET' });
    return response?.data || [];
};

export const createUserCaptionTemplate = async (code: string, caption: string): Promise<any> => {
    const response = await apiFetch('/api/me/templates', {
        method: 'POST',
        body: JSON.stringify({ code, caption }),
    });
    return response?.data;
};

export const getUserCaptionTemplate = async (id: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${id}`, { method: 'GET' });
    return response?.data;
};

export const updateUserCaptionTemplate = async (id: string, code: string, caption: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${id}`, {
        method: 'PUT',
        body: JSON.stringify({ code, caption }),
    });
    return response?.data;
};

export const deleteUserCaptionTemplate = async (id: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${id}`, { method: 'DELETE' });
    return response?.data;
};

export const createUserCaptionTemplateButton = async (templateId: string, nameButton: string, buttonUrl: string, style?: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${templateId}/buttons`, {
        method: 'POST',
        body: JSON.stringify({ nameButton, buttonUrl, style }),
    });
    return response?.data;
};

export const updateUserCaptionTemplateButton = async (templateId: string, buttonId: string, nameButton: string, buttonUrl: string, style?: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${templateId}/buttons/${buttonId}`, {
        method: 'PUT',
        body: JSON.stringify({ nameButton, buttonUrl, style }),
    });
    return response?.data;
};

export const deleteUserCaptionTemplateButton = async (templateId: string, buttonId: string): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${templateId}/buttons/${buttonId}`, { method: 'DELETE' });
    return response?.data;
};

export const updateUserCaptionTemplateLayout = async (templateId: string, layout: { buttonId: string }[][]): Promise<any> => {
    const response = await apiFetch(`/api/me/templates/${templateId}/layout`, {
        method: 'PUT',
        body: JSON.stringify({ layout }),
    });
    return response?.data;
};

/* ===== Post Templates (Rascunhos) ===== */
export const getPostTemplates = async (): Promise<UserPostTemplate[]> => {
    const response = await apiFetch('/api/me/post-templates', { method: 'GET' });
    return response?.data || [];
};

export const savePostTemplate = async (name: string): Promise<UserPostTemplate> => {
    const response = await apiFetch('/api/me/post-templates', {
        method: 'POST',
        body: JSON.stringify({ name }),
    });
    return response?.data;
};

export const deletePostTemplate = async (id: string): Promise<void> => {
    await apiFetch(`/api/me/post-templates/${id}`, { method: 'DELETE' });
};

export const loadPostTemplate = async (id: string): Promise<any> => {
    const response = await apiFetch(`/api/me/post-templates/${id}/load`, { method: 'POST' });
    return response?.data;
};
