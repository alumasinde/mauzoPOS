import { api } from '#lib/api.ts';
import type { Customer } from '@mauzo/types';

/** One loyalty point movement (server wire shape). */
export interface LoyaltyTxn {
  id: number;
  customer_id: string;
  customer_name?: string;
  sale_id?: string;
  points: string;
  kind: 'earn' | 'redeem' | 'adjust';
  note: string;
  created_at: string;
}

export interface LoyaltyBalance {
  customer: Customer;
  points: string;
  point_value: string;
  points_per_100: string;
  recent: LoyaltyTxn[];
}

export function listTxns() {
  return api.get<LoyaltyTxn[]>('/api/v1/t/loyalty/txns');
}

export function balance(customerId: string) {
  return api.get<LoyaltyBalance>(`/api/v1/t/loyalty/customers/${customerId}`);
}

export function adjust(customerId: string, points: string, note: string) {
  return api.post<LoyaltyTxn>(`/api/v1/t/loyalty/customers/${customerId}/adjust`, { points, note });
}
