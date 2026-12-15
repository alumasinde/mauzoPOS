import { api } from '#lib/api.ts';

/** One effective-dated statutory rate row. */
export interface TaxRateRow {
  id: number;
  code: string;
  rate: string;
  effective_from: string;
  note: string;
  created_at: string;
}

/** A KRA tax type with the rate in force today (GET /t/tax/types). */
export interface TaxType {
  code: 'A' | 'B' | 'C' | 'D' | 'E';
  label: string;
  charges_vat: boolean;
  current_rate: string;
  history: TaxRateRow[];
}

/** Offline fallback: the statutory defaults. */
export const DEFAULT_TAX_TYPES: Pick<TaxType, 'code' | 'label' | 'charges_vat' | 'current_rate'>[] = [
  { code: 'A', label: 'Exempt', charges_vat: false, current_rate: '0' },
  { code: 'B', label: 'Standard VAT', charges_vat: true, current_rate: '16' },
  { code: 'C', label: 'Zero-rated', charges_vat: false, current_rate: '0' },
  { code: 'D', label: 'Non-VAT', charges_vat: false, current_rate: '0' },
  { code: 'E', label: 'Reduced VAT', charges_vat: true, current_rate: '8' },
];

/** "B — Standard VAT 16%" */
export function taxTypeLabel(t: Pick<TaxType, 'code' | 'label' | 'charges_vat' | 'current_rate'>): string {
  return `${t.code} — ${t.label}${t.charges_vat ? ` ${Number(t.current_rate)}%` : ''}`;
}

export const taxApi = {
  types: () => api.get<TaxType[]>('/api/v1/t/tax/types'),
};
