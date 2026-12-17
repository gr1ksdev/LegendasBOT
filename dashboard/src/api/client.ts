export class ApiError extends Error {
    status: number;
    constructor(message: string, status: number) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
    }
}

/** Sessão expirada/inválida: o App escuta e volta pra tela de
 * autenticação em vez de cada tela mostrar um erro solto. */
export const UNAUTHORIZED_EVENT = 'legendasbot:unauthorized';

export const csrfToken = (): string => {
    const match = document.cookie.match(/(?:^|; )csrf_token=([^;]*)/);
    return match ? decodeURIComponent(match[1]) : '';
};

export interface ApiRequestInit extends RequestInit {
    /** Teto da chamada; uploads passam um valor maior. */
    timeoutMs?: number;
    /** GET sem dedupe/cache (ex.: polling que precisa do dado fresco). */
    noCache?: boolean;
}

const DEFAULT_TIMEOUT_MS = 20_000;
/** Janela curta só pra colapsar chamadas duplicadas (overview +
 * página, troca de aba, StrictMode) sem servir dado velho. */
const GET_CACHE_TTL_MS = 5_000;

interface CacheEntry {
    expiresAt: number;
    promise: Promise<unknown>;
}

const getCache = new Map<string, CacheEntry>();
/** Teto de entradas: sem ele, URLs com query variada (logs/filtros)
 * acumulavam promises na sessão inteira do Mini App. */
const GET_CACHE_MAX_ENTRIES = 128;

/** Mutação (inclusive via fetch direto) invalida os GETs cacheados. */
export function invalidateApiCache(): void {
    getCache.clear();
}

export function isAbortError(err: unknown): boolean {
    return err instanceof DOMException && err.name === 'AbortError';
}

function notifyUnauthorized(url: string): void {
    // Login recusado não é sessão expirada: o App já trata na tela.
    if (url.includes('/api/login')) return;
    invalidateApiCache();
    window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT));
}

/** fetch com timeout próprio combinado ao signal do chamador.
 * Timeout vira ApiError(0) legível; abort do chamador continua
 * AbortError pra quem chamou ignorar em silêncio. 401 avisa o App. */
export async function fetchWithTimeout(
    url: string,
    options: ApiRequestInit = {},
): Promise<Response> {
    const { timeoutMs = DEFAULT_TIMEOUT_MS, signal, noCache: _noCache, ...init } = options;
    const controller = new AbortController();
    let timedOut = false;
    const timer = window.setTimeout(() => {
        timedOut = true;
        controller.abort();
    }, timeoutMs);
    const onCallerAbort = () => controller.abort(signal?.reason);
    if (signal) {
        if (signal.aborted) controller.abort(signal.reason);
        else signal.addEventListener('abort', onCallerAbort, { once: true });
    }
    try {
        const response = await fetch(url, { ...init, signal: controller.signal });
        // Mutação via fetch direto (multipart etc.) também invalida
        // o cache de GET — centralizado aqui para nenhum chamador
        // novo esquecer o invalidateApiCache manual.
        const method = (init.method || 'GET').toUpperCase();
        if (method !== 'GET' && method !== 'HEAD') invalidateApiCache();
        if (response.status === 401) notifyUnauthorized(url);
        return response;
    } catch (err) {
        const method = (init.method || 'GET').toUpperCase();
        if (method !== 'GET' && method !== 'HEAD') invalidateApiCache();
        if (timedOut) {
            throw new ApiError(
                'A conexão demorou demais e a chamada foi cancelada. Tente de novo.',
                0,
            );
        }
        throw err;
    } finally {
        window.clearTimeout(timer);
        signal?.removeEventListener('abort', onCallerAbort);
    }
}

async function performApiFetch(url: string, options: ApiRequestInit): Promise<unknown> {
    const method = (options.method || 'GET').toUpperCase();
    const response = await fetchWithTimeout(url, {
        ...options,
        credentials: 'include',
        headers: {
            'Content-Type': 'application/json',
            // Double-submit CSRF: o servidor exige header == cookie
            // nas mutações autenticadas por cookie.
            ...(method !== 'GET' && method !== 'HEAD' ? { 'X-CSRF-Token': csrfToken() } : {}),
            ...(options.headers || {}),
        },
    });

    if (!response.ok) {
        const errBody = await response.text().catch(() => '');
        // O backend responde { success: false, message } — mostra a
        // mensagem limpa, não o JSON cru.
        let message = errBody;
        try {
            const parsed = JSON.parse(errBody) as { message?: string };
            if (parsed.message) message = parsed.message;
        } catch {
            // corpo não-JSON: mantém o texto como veio
        }
        throw new ApiError(message || `API Error (${response.status})`, response.status);
    }

    if (response.status !== 204) {
        try {
            return await response.json();
        } catch {
            return null;
        }
    }
    return null;
}

/** Rejeita com AbortError se o chamador abortar, sem cancelar a
 * chamada compartilhada que outros consumidores ainda aguardam. */
function withCallerSignal<T>(promise: Promise<T>, signal?: AbortSignal | null): Promise<T> {
    if (!signal) return promise;
    if (signal.aborted) return Promise.reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
    return new Promise<T>((resolve, reject) => {
        const onAbort = () => reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
        signal.addEventListener('abort', onAbort, { once: true });
        promise.then(
            (value) => {
                signal.removeEventListener('abort', onAbort);
                resolve(value);
            },
            (err) => {
                signal.removeEventListener('abort', onAbort);
                reject(err);
            },
        );
    });
}

export const apiFetch = async <T = any>(url: string, options: ApiRequestInit = {}): Promise<T> => {
    const method = (options.method || 'GET').toUpperCase();
    if (method !== 'GET' || options.noCache) {
        try {
            return (await performApiFetch(url, options)) as T;
        } finally {
            if (method !== 'GET') invalidateApiCache();
        }
    }
    // GET: dedupe de chamadas simultâneas + cache curtíssimo.
    // O signal do chamador não vai pra chamada compartilhada (um
    // abort não derruba os outros); ele só rejeita este consumidor.
    const now = Date.now();
    let entry = getCache.get(url);
    if (!entry || entry.expiresAt <= now) {
        const { signal: _signal, ...sharedOptions } = options;
        const promise = performApiFetch(url, sharedOptions);
        entry = { expiresAt: now + GET_CACHE_TTL_MS, promise };
        if (getCache.size >= GET_CACHE_MAX_ENTRIES) {
            for (const [key, old] of getCache) {
                if (old.expiresAt <= now || getCache.size >= GET_CACHE_MAX_ENTRIES) {
                    getCache.delete(key);
                }
                if (getCache.size < GET_CACHE_MAX_ENTRIES) break;
            }
        }
        getCache.set(url, entry);
        // Erro não fica cacheado: próxima chamada tenta de novo.
        promise.catch(() => {
            if (getCache.get(url) === entry) getCache.delete(url);
        });
    }
    return withCallerSignal(entry.promise, options.signal) as Promise<T>;
};
