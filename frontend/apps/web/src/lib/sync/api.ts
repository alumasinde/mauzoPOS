import { api } from '#lib/api.ts';

/** Sync health of one till (GET /t/sync/overview items). */
export interface TerminalHealth {
  id: string;
  name: string;
  branch_name: string;
  status: string;
  activated_at: string | null;
  last_seen_at: string | null;
  app_version: string | null;
  pending: number;
  failed: number;
  oldest_pending_at: string | null;
  catalog_synced_at: string | null;
  last_upload_at: string | null;
  last_error: string;
  reported_at: string | null;
  open_conflicts: number;
  open_dead_letters: number;
  online: boolean;
  health: 'attention' | 'backlog' | 'offline' | 'healthy' | 'not_activated';
}

export interface SyncOverview {
  terminals: number;
  online: number;
  needs_attention: number;
  pending_sales: number;
  failed_sales: number;
  open_conflicts: number;
  open_dead_letters: number;
  items: TerminalHealth[];
}

export type ConflictKind =
  | 'price_mismatch'
  | 'oversold'
  | 'offline_authorization'
  | 'credit_limit'
  | 'mpesa_unverified'
  | 'product_archived';

export interface SyncConflict {
  id: string;
  kind: ConflictKind;
  summary: string;
  status: 'open' | 'resolved';
  branch_name: string;
  terminal_name: string;
  sale_id: string;
  receipt_no: number;
  sale_total: string;
  sold_at: string | null;
  created_at: string;
  resolved_at: string | null;
  resolved_by: string;
  resolution_note: string;
  details: Record<string, unknown> | null;
}

export interface DeadLetter {
  id: string;
  key: string;
  status: 'open' | 'resolved' | 'dismissed';
  error_code: string;
  error_message: string;
  attempts: number;
  branch_name: string;
  terminal_name: string;
  first_seen_at: string;
  last_seen_at: string;
  resolved_at: string | null;
  resolved_by: string;
  resolution_note: string;
  sale_id: string;
  sale: {
    sold_at: string;
    cashier: string;
    lines: number;
    paid: string;
    methods: string;
    offline: boolean;
    order_discount?: string;
  } | null;
}

export interface ReplayResult {
  status: 'accepted' | 'duplicate' | 'refused' | 'retry';
  sale_id?: string;
  receipt_no?: number;
  code?: string;
  message?: string;
  conflicts?: string[];
}

interface Page<T> {
  items: T[];
  total: number;
}

function qs(params: Record<string, string | number>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== '' && v !== undefined) p.set(k, String(v));
  return p.toString();
}

export const syncApi = {
  overview: () => api.get<SyncOverview>('/api/v1/t/sync/overview'),
  conflicts: (status: string, kind: string, page: number, perPage = 25) =>
    api.get<Page<SyncConflict>>(`/api/v1/t/sync/conflicts?${qs({ status, kind, page, per_page: perPage })}`),
  resolve: (id: string, note: string) => api.post(`/api/v1/t/sync/conflicts/${id}/resolve`, { note }),
  deadLetters: (status: string, page: number, perPage = 25) =>
    api.get<Page<DeadLetter>>(`/api/v1/t/sync/dead-letters?${qs({ status, page, per_page: perPage })}`),
  retry: (id: string) => api.post<ReplayResult>(`/api/v1/t/sync/dead-letters/${id}/retry`),
  dismiss: (id: string, note: string) => api.post(`/api/v1/t/sync/dead-letters/${id}/dismiss`, { note }),
};

/** Plain-language labels for conflict kinds. */
export const KIND_LABELS: Record<ConflictKind, string> = {
  price_mismatch: 'Price changed',
  oversold: 'Oversold',
  offline_authorization: 'Offline approval',
  credit_limit: 'Over credit limit',
  mpesa_unverified: 'M-Pesa unverified',
  product_archived: 'Archived product',
};

/** "5 min ago" style age for an ISO time. */
export function ago(iso: string | null | undefined): string {
  if (!iso) return 'never';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '-';
  const s = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (s < 60) return 'just now';
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  return h < 48 ? `${h} h ago` : `${Math.round(h / 24)} days ago`;
}
