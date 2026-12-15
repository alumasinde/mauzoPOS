import type { Paginated } from '@mauzo/types';
import { api } from '#lib/api.ts';

export type DeviceStatus = 'new' | 'active' | 'error' | '';
export type InvoiceStatus = 'pending' | 'signed' | 'rejected' | 'review' | 'cancelled';

/** A branch and its eTIMS (OSCU) device (GET /t/etims/devices). */
export interface EtimsDevice {
  branch_id: string;
  branch_name: string;
  configured: boolean;
  environment: 'sandbox' | 'production' | '';
  tin: string;
  bhf_id: string;
  device_serial: string;
  status: DeviceStatus;
  enabled: boolean;
  enabled_at: string | null;
  has_key: boolean;
  cu_id: string;
  taxpayer_name: string;
  kra_branch_name: string;
  last_invoice_no: number;
  codes_synced_at: string | null;
  initialized_at: string | null;
  last_ok_at: string | null;
  last_error: string;
}

export interface DeviceConfig {
  environment: 'sandbox' | 'production';
  tin: string;
  bhf_id: string;
  device_serial: string;
  cmc_key?: string;
  cu_id?: string;
}

export interface ReadinessCheck {
  key: string;
  ok: boolean;
  label: string;
  detail?: string;
  count?: number;
  sample?: { id: string; name: string; sku: string }[];
}

export interface Readiness {
  ready: boolean;
  checks: ReadinessCheck[];
}

export interface EtimsCounts {
  pending: number;
  signed: number;
  rejected: number;
  review: number;
  cancelled: number;
  oldest_pending_at: string | null;
}

export interface EtimsInvoice {
  id: number;
  branch: string;
  kind: 'sale' | 'return' | 'void';
  receipt_type: string;
  trader_invoice_no: string;
  receipt_no: number;
  sale_id: string;
  invoice_no: number | null;
  original_invoice_no: number | null;
  status: InvoiceStatus;
  total: string;
  attempts: number;
  next_attempt_at: string;
  result_code: string;
  last_error: string;
  cu_invoice_no: string;
  signature: string;
  signed_at: string | null;
  created_at: string;
  request?: string;
  response?: string;
}

export interface ItemClass {
  code: string;
  name: string;
  level: number;
  tax_code: string | null;
}

export interface EtimsCode {
  class: string;
  code: string;
  name: string;
}

const base = '/api/v1/t/etims';

export const etimsApi = {
  devices: () => api.get<EtimsDevice[]>(`${base}/devices`),
  configure: (branch: string, cfg: DeviceConfig) => api.put<EtimsDevice>(`${base}/devices/${branch}`, cfg),
  initialize: (branch: string) => api.post<EtimsDevice>(`${base}/devices/${branch}/initialize`),
  syncCodes: (branch: string) =>
    api.post<{ codes: number; item_classes: number }>(`${base}/devices/${branch}/codes`),
  enable: (branch: string, enabled: boolean) =>
    api.post<EtimsDevice>(`${base}/devices/${branch}/enable`, { enabled }),
  readiness: () => api.get<Readiness>(`${base}/readiness`),
  summary: () => api.get<EtimsCounts>(`${base}/summary`),
  invoices: (status: string, q: string, page: number, perPage = 25): Promise<Paginated<EtimsInvoice>> =>
    api.list<EtimsInvoice>(`${base}/invoices`, { status, q, page, per_page: perPage }),
  invoice: (id: number) => api.get<EtimsInvoice>(`${base}/invoices/${id}`),
  retry: (id: number) => api.post(`${base}/invoices/${id}/retry`),
  sendNow: () => api.post<EtimsCounts>(`${base}/send-now`),
  itemClasses: (q: string) => api.get<ItemClass[]>(`${base}/item-classes?q=${encodeURIComponent(q)}`),
  codes: (cls: '10' | '17' | '05') => api.get<EtimsCode[]>(`${base}/codes/${cls}`),
};

export const STATUS_LABEL: Record<InvoiceStatus, string> = {
  pending: 'Waiting to send',
  signed: 'Signed by KRA',
  rejected: 'Refused by KRA',
  review: 'Check on KRA portal',
  cancelled: 'Not sent (voided first)',
};

export const STATUS_TONE: Record<InvoiceStatus, 'neutral' | 'info' | 'success' | 'warning' | 'danger'> = {
  pending: 'info',
  signed: 'success',
  rejected: 'danger',
  review: 'warning',
  cancelled: 'neutral',
};

export const KIND_LABEL: Record<EtimsInvoice['kind'], string> = {
  sale: 'Sale',
  return: 'Credit note (refund)',
  void: 'Credit note (void)',
};
