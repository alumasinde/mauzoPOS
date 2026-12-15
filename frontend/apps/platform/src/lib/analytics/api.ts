import { api } from '#lib/api.ts';

export interface TenantSales {
  tenant: string;
  slug: string;
  status: string;
  sales: number;
  total: string;
}

/** GET /platform/analytics/overview */
export interface PlatformOverview {
  tenants_total: number;
  tenants_by_status: Record<string, number>;
  users_total: number;
  terminals_total: number;
  terminals_online: number;
  active_tenants_30d: number;
  sales_total_30d: string;
  top_tenants: TenantSales[];
  sync: {
    pending_sales: number;
    failed_sales: number;
    tills_with_backlog: number;
    open_conflicts: number;
    open_dead_letters: number;
  };
  etims: { devices_live: number; devices_error: number; pending: number; rejected: number; review: number };
}

/** A till (any tenant) that needs attention: GET /platform/analytics/sync */
export interface TillHealth {
  tenant: string;
  slug: string;
  branch: string;
  terminal: string;
  app_version: string | null;
  last_seen_at: string | null;
  pending: number;
  failed: number;
  oldest_pending_at: string | null;
  last_error: string;
  open_conflicts: number;
  open_dead_letters: number;
}

export const analyticsApi = {
  overview: () => api.get<PlatformOverview>('/api/v1/platform/analytics/overview'),
  tills: () => api.get<TillHealth[]>('/api/v1/platform/analytics/sync'),
};
