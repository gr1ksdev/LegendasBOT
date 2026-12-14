import { apiFetch } from './client';

/* Histórico de emojis personalizados do usuário, com cache
 * compartilhado entre os editores (mesmo comportamento da legacy). */

let cachedEmojiHistory: string[] | null = null;
let emojiHistoryPromise: Promise<string[]> | null = null;

export const getCachedEmojiHistory = (): string[] => cachedEmojiHistory || [];

export const fetchEmojiHistory = async (): Promise<string[]> => {
    if (cachedEmojiHistory) return cachedEmojiHistory;
    if (emojiHistoryPromise) return emojiHistoryPromise;

    emojiHistoryPromise = (async () => {
        try {
            const response = (await apiFetch('/api/emoji/history')) as { ids?: string[] } | null;
            cachedEmojiHistory = response?.ids || [];
            return cachedEmojiHistory;
        } catch {
            return [];
        } finally {
            emojiHistoryPromise = null;
        }
    })();

    return emojiHistoryPromise;
};
