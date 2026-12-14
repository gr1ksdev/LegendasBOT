/* Tipos locais da nova dashboard. Os tipos da API são gerados do
 * OpenAPI em types.generated.ts (npm run gen:types). */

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
        colorScheme: "light" | "dark";
        initData: string;
        initDataUnsafe: {
          query_id?: string;
          user?: TelegramUser;
          auth_date?: string | number;
          hash?: string;
        };
        BackButton: {
          isVisible: boolean;
          show: () => void;
          hide: () => void;
          onClick: (callback: () => void) => void;
          offClick: (callback: () => void) => void;
        };
        CloudStorage?: {
          setItem: (key: string, value: string, callback?: (error: Error | null, success?: boolean) => void) => void;
        };
      };
    };
  }
}

export {};
