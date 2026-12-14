import { api } from '#lib/api.ts';
import type { MoneyString } from '@mauzo/types';

/** A vendor the business buys stock from (server wire shape). */
export interface Supplier {
  id: string;
  code: string;
  name: string;
  contact_name: string;
  phone: string;
  email: string;
  kra_pin: string;
  address: string;
  payment_terms: string;
  notes: string | null;
  status: 'active' | 'archived';
  created_at: string;
  invoiced: MoneyString;
  paid: MoneyString;
  return_credit: MoneyString;
  balance: MoneyString;
}

export interface SupplierInput {
  code: string;
  name: string;
  contact_name: string;
  phone: string;
  email: string;
  kra_pin: string;
  address: string;
  payment_terms: string;
  notes: string | null;
}

export interface OrderItem {
  line_no: number;
  name: string;
  sku: string;
  qty: string;
  received_qty: string;
  unit_cost: MoneyString;
  total: MoneyString;
  product_id: string;
  variant_id: string | null;
}

export type OrderStatus = 'draft' | 'approved' | 'partially_received' | 'received' | 'cancelled';

export interface PurchaseOrder {
  id: string;
  order_no: number;
  status: OrderStatus;
  expected_date: string | null;
  subtotal: MoneyString;
  total: MoneyString;
  notes: string;
  approved_at: string | null;
  cancelled_at: string | null;
  cancel_reason: string;
  created_at: string;
  branch: string;
  supplier: string;
  supplier_id: string;
  created_by_name: string;
  approved_by_name: string;
  line_count: number;
  ordered_qty: string;
  received_qty: string;
  items: OrderItem[];
}

export interface OrderItemInput {
  product_id: string;
  variant_id?: string;
  qty: string;
  unit_cost?: string;
}

export interface OrderInput {
  supplier_id: string;
  branch_id: string;
  expected_date?: string;
  notes: string;
  items: OrderItemInput[];
}

export interface ReceiveItemInput {
  product_id: string;
  variant_id?: string;
  qty: string;
  unit_cost?: string;
  location_id?: string;
  batch_no?: string;
  expiry?: string;
}

export interface GRNItem {
  batch_no: string;
  expiry_date: string | null;
  qty: string;
  unit_cost: MoneyString;
  name: string;
  sku: string;
  product_id: string;
  variant_id: string | null;
}

export interface GRN {
  id: string;
  grn_no: number;
  status: string;
  note: string;
  received_at: string;
  order_no: number;
  order_id: string;
  supplier: string;
  branch: string;
  created_by_name: string;
  items: GRNItem[];
}

export interface SupplierReturnItem {
  batch_no: string;
  qty: string;
  unit_cost: MoneyString;
  name: string;
  sku: string;
  product_id: string;
  variant_id: string | null;
}

export interface SupplierReturn {
  id: string;
  return_no: number;
  status: string;
  reason: string;
  total: MoneyString;
  created_at: string;
  supplier: string;
  supplier_id: string;
  branch: string;
  created_by_name: string;
  items: SupplierReturnItem[];
}

export interface ReturnInput {
  supplier_id: string;
  branch_id: string;
  reason: string;
  items: { product_id: string; qty: string; unit_cost?: string; batch_no?: string }[];
}

export interface SupplierInvoice {
  id: string;
  invoice_no: string;
  invoice_date: string;
  due_date: string | null;
  amount: MoneyString;
  paid: MoneyString;
  status: 'unpaid' | 'partial' | 'paid' | 'voided';
  note: string;
  created_at: string;
  supplier: string;
  supplier_id: string;
  order_no: number | null;
  created_by_name: string;
}

export interface InvoiceInput {
  supplier_id: string;
  order_id?: string;
  invoice_no: string;
  invoice_date: string;
  due_date?: string;
  amount: string;
  note: string;
}

export interface SupplierPayment {
  id: string;
  payment_no: number;
  method: string;
  amount: MoneyString;
  reference: string;
  paid_at: string;
  supplier: string;
  supplier_id: string;
  invoice_no: string | null;
  created_by_name: string;
}

export interface PaymentInput {
  supplier_id: string;
  invoice_id?: string;
  method: string;
  amount: string;
  reference: string;
  paid_at?: string;
}

export interface Paged<T> {
  data: T[];
  meta: { total: number; page: number; per_page: number };
}

interface ListFilters {
  status?: string;
  q?: string;
  supplier_id?: string;
  branch_id?: string;
  receivable?: boolean;
}

function qs(f: ListFilters, page: number, per = 25): Record<string, string | number> {
  const q: Record<string, string | number> = { page, per_page: per };
  for (const [k, v] of Object.entries(f)) {
    if (v === undefined || v === '' || v === false) continue;
    q[k] = v === true ? '1' : v;
  }
  return q;
}

export const purchasingApi = {
  suppliers: (f: ListFilters, page = 1) => api.list<Supplier>('/api/v1/t/suppliers', qs(f, page)),
  createSupplier: (body: SupplierInput) => api.post<Supplier>('/api/v1/t/suppliers', body),
  updateSupplier: (id: string, body: SupplierInput) => api.patch<Supplier>(`/api/v1/t/suppliers/${id}`, body),
  archiveSupplier: (id: string) => api.post(`/api/v1/t/suppliers/${id}/archive`),

  orders: (f: ListFilters, page = 1) => api.list<PurchaseOrder>('/api/v1/t/purchase-orders', qs(f, page)),
  order: (id: string) => api.get<PurchaseOrder>(`/api/v1/t/purchase-orders/${id}`),
  createOrder: (body: OrderInput) => api.post<PurchaseOrder>('/api/v1/t/purchase-orders', body),
  updateOrder: (id: string, body: OrderInput) =>
    api.patch<PurchaseOrder>(`/api/v1/t/purchase-orders/${id}`, body),
  approveOrder: (id: string) => api.post<PurchaseOrder>(`/api/v1/t/purchase-orders/${id}/approve`),
  cancelOrder: (id: string, reason: string) =>
    api.post<PurchaseOrder>(`/api/v1/t/purchase-orders/${id}/cancel`, { reason }),
  receive: (id: string, note: string, items: ReceiveItemInput[]) =>
    api.post<GRN>(`/api/v1/t/purchase-orders/${id}/receive`, { note, items }),

  grns: (f: ListFilters, page = 1) => api.list<GRN>('/api/v1/t/grns', qs(f, page)),
  grn: (id: string) => api.get<GRN>(`/api/v1/t/grns/${id}`),

  returns: (f: ListFilters, page = 1) => api.list<SupplierReturn>('/api/v1/t/supplier-returns', qs(f, page)),
  createReturn: (body: ReturnInput) => api.post<SupplierReturn>('/api/v1/t/supplier-returns', body),

  invoices: (f: ListFilters, page = 1) =>
    api.list<SupplierInvoice>('/api/v1/t/supplier-invoices', qs(f, page)),
  createInvoice: (body: InvoiceInput) => api.post<SupplierInvoice>('/api/v1/t/supplier-invoices', body),
  voidInvoice: (id: string) => api.post(`/api/v1/t/supplier-invoices/${id}/void`),

  payments: (f: ListFilters, page = 1) =>
    api.list<SupplierPayment>('/api/v1/t/supplier-payments', qs(f, page)),
  recordPayment: (body: PaymentInput) => api.post<SupplierPayment>('/api/v1/t/supplier-payments', body),
};
