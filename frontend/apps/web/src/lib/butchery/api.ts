import { api } from '#lib/api.ts';
import type { MoneyString } from '@mauzo/types';

/** A registered carcass (server wire shape). */
export interface Carcass {
  public_id: string;
  branch_id: number;
  product_id: number;
  ref_no: string;
  weight_kg: string;
  cost: MoneyString;
  status: 'open' | 'closed';
  note: string;
  created_at: string;
  product_name: string | null;
  product_sku: string | null;
  supplier_name: string | null;
  used_kg: MoneyString;
}

export interface Breakdown {
  id: number;
  product_id: number;
  qty_kg: string;
  expected_pct: string | null;
  note: string;
  created_at: string;
  product_name: string | null;
  product_sku: string | null;
}

export interface CarcassDetail {
  carcass: Carcass;
  breakdowns: Breakdown[];
  used_kg: string;
  yield_pct: string;
  cost_per_kg: string;
}

export interface CarcassInput {
  product_id: string;
  supplier_id?: string;
  ref_no?: string;
  weight_kg: string;
  cost: string;
  note?: string;
}

export interface BreakdownInput {
  product_id: string;
  qty_kg: string;
  expected_pct?: string;
  note?: string;
  close?: boolean;
}

export function listCarcasses(status?: string) {
  const q = status ? `?status=${status}` : '';
  return api.get<Carcass[]>(`/api/v1/t/butchery/carcasses${q}`);
}

export function getCarcass(id: string) {
  return api.get<CarcassDetail>(`/api/v1/t/butchery/carcasses/${id}`);
}

export function createCarcass(input: CarcassInput) {
  return api.post<Carcass>('/api/v1/t/butchery/carcasses', input);
}

export function addBreakdown(id: string, input: BreakdownInput) {
  return api.post<CarcassDetail>(`/api/v1/t/butchery/carcasses/${id}/breakdowns`, input);
}

export function closeCarcass(id: string) {
  return api.post<CarcassDetail>(`/api/v1/t/butchery/carcasses/${id}/close`, {});
}
