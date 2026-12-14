import { api } from '#lib/api.ts';

/** One derived item in the top-bar bell feed. */
export interface AppNotification {
  key: string;
  kind: 'low_stock' | 'expiry' | 'mpesa' | 'shifts' | 'purchasing';
  severity: 'info' | 'warn' | 'danger';
  title: string;
  body: string;
  link: string;
  at: string;
  read: boolean;
}

export interface Feed {
  items: AppNotification[];
  unread: number;
}

export const notificationsApi = {
  feed: () => api.get<Feed>('/api/v1/t/notifications'),
  read: (keys: string[]) => api.post('/api/v1/t/notifications/read', { keys }),
  readAll: () => api.post('/api/v1/t/notifications/read-all'),
};
