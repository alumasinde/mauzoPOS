import { api } from '#lib/api.ts';
import type { MoneyString } from '@mauzo/types';

export type DeliveryStatus = 'pending' | 'dispatched' | 'delivered' | 'failed' | 'cancelled';

/** A delivery order (server wire shape). */
export interface DeliveryOrder {
  public_id: string;
  branch_id: number;
  sale_id: number | null;
  customer_id: number | null;
  address: string;
  phone: string;
  rider_name: string;
  rider_phone: string;
  fee: MoneyString;
  status: DeliveryStatus;
  note: string;
  created_at: string;
  dispatched_at: string | null;
  delivered_at: string | null;
  customer_name: string | null;
  sale_public: string | null;
  sale_total: MoneyString | null;
}

export interface DeliveryInput {
  sale_id?: string;
  customer_id?: string;
  address: string;
  phone?: string;
  rider_name?: string;
  rider_phone?: string;
  fee?: string;
  note?: string;
}

export function listDeliveries(status?: string) {
  const q = status ? `?status=${status}` : '';
  return api.get<DeliveryOrder[]>(`/api/v1/t/deliveries${q}`);
}

export function createDelivery(input: DeliveryInput) {
  return api.post<DeliveryOrder>('/api/v1/t/deliveries', input);
}

export function updateDelivery(id: string, input: DeliveryInput & { status?: DeliveryStatus }) {
  return api.patch<DeliveryOrder>(`/api/v1/t/deliveries/${id}`, input);
}
