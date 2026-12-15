import { api } from '#lib/api.ts';
import { auth } from '#lib/auth.svelte.ts';
import { branch } from '#lib/branch.svelte.ts';
import type { MoneyString } from '@mauzo/types';

export interface SalesSummary {
  count: number;
  subtotal: MoneyString;
  discount: MoneyString;
  tax: MoneyString;
  total: MoneyString;
  refunds: MoneyString;
}

export interface SalesRow {
  label: string;
  detail: string;
  count: number;
  qty: string;
  subtotal: MoneyString;
  discount: MoneyString;
  tax: MoneyString;
  total: MoneyString;
}

export interface SalesReport {
  group_by: string;
  summary: SalesSummary;
  rows: SalesRow[];
}

export interface TaxRow {
  rate: string;
  sales: number;
  qty: string;
  taxable: MoneyString;
  tax: MoneyString;
  gross: MoneyString;
}

export interface TaxReport {
  rows: TaxRow[];
  taxable: MoneyString;
  tax: MoneyString;
  gross: MoneyString;
}

export interface ValuationRow {
  product: string;
  sku: string;
  variant: string;
  branch: string;
  qty: string;
  avg_cost: MoneyString;
  value: MoneyString;
}

export interface MovementRow {
  product: string;
  sku: string;
  received: string;
  sold: string;
  returned: string;
  adjusted: string;
  wasted: string;
  net: string;
}

export interface ExpiryRow {
  product: string;
  sku: string;
  variant: string;
  branch: string;
  batch_no: string;
  expiry: string;
  days: number;
  qty: string;
  value: MoneyString;
}

export interface DeadStockRow {
  product: string;
  sku: string;
  variant: string;
  branch: string;
  qty: string;
  value: MoneyString;
  last_sale: string | null;
}

export interface MpesaRow {
  day: string;
  collections: number;
  collected: MoneyString;
  allocated: MoneyString;
  unallocated: MoneyString;
}

export interface MpesaReport {
  rows: MpesaRow[];
  collected: MoneyString;
  collections: number;
  allocated: MoneyString;
  allocated_count: number;
  unallocated: MoneyString;
  unallocated_count: number;
  pending: number;
  reversed: MoneyString;
}

export interface BranchRow {
  branch: string;
  sales_count: number;
  sales_total: MoneyString;
  tax: MoneyString;
  mpesa_collected: MoneyString;
  stock_value: MoneyString;
  low_stock: number;
}

export interface ReportFilters {
  from?: string;
  until?: string;
  branch_id?: string;
  days?: number;
  group_by?: string;
  report?: string;
}

function qs(f: ReportFilters): Record<string, string | number> {
  const q: Record<string, string | number> = {};
  for (const [k, v] of Object.entries(f)) {
    if (v === undefined || v === '' || v === 0) continue;
    q[k] = v;
  }
  return q;
}

export type InventoryReportKind = 'valuation' | 'movements' | 'expiry' | 'dead_stock';

export const reportsApi = {
  sales: (f: ReportFilters) => api.get<SalesReport>('/api/v1/t/reports/sales', { query: qs(f) }),
  tax: (f: ReportFilters) => api.get<TaxReport>('/api/v1/t/reports/tax', { query: qs(f) }),
  valuation: (f: ReportFilters) =>
    api.get<ValuationRow[]>('/api/v1/t/reports/inventory', { query: qs({ ...f, report: 'valuation' }) }),
  movements: (f: ReportFilters) =>
    api.get<MovementRow[]>('/api/v1/t/reports/inventory', { query: qs({ ...f, report: 'movements' }) }),
  expiry: (f: ReportFilters) =>
    api.get<ExpiryRow[]>('/api/v1/t/reports/inventory', { query: qs({ ...f, report: 'expiry' }) }),
  deadStock: (f: ReportFilters) =>
    api.get<DeadStockRow[]>('/api/v1/t/reports/inventory', { query: qs({ ...f, report: 'dead_stock' }) }),
  mpesa: (f: ReportFilters) => api.get<MpesaReport>('/api/v1/t/reports/mpesa', { query: qs(f) }),
  branches: (f: ReportFilters) => api.get<BranchRow[]>('/api/v1/t/reports/branches', { query: qs(f) }),
};

function exportQuery(name: string, f: ReportFilters, format: ExportFormat): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(qs(f))) p.set(k, String(v));
  p.set('format', format);
  return `/api/v1/t/reports/export/${name}?${p.toString()}`;
}

/** Export file formats the API renders. */
export type ExportFormat = 'csv' | 'xlsx' | 'pdf';

/** Downloads a report export with the bearer token (window.open cannot send it). */
export async function downloadExport(name: string, f: ReportFilters, format: ExportFormat): Promise<void> {
  const res = await fetch(exportQuery(name, f, format), {
    headers: {
      Authorization: `Bearer ${auth.token ?? ''}`,
      ...branch.header(),
    },
  });
  if (!res.ok) throw new Error(`Export failed (${res.status})`);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  const file = res.headers.get('Content-Disposition')?.match(/filename="?([^";]+)/)?.[1];
  a.href = url;
  a.download = file ?? `${name}.${format}`;
  a.click();
  URL.revokeObjectURL(url);
}
