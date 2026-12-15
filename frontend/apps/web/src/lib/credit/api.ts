import { api } from '#lib/api.ts';
import type { Customer, MoneyString } from '@mauzo/types';

/** A recorded credit repayment (server wire shape). */
export interface CreditPayment {
  public_id: string;
  customer_id: string;
  customer_name?: string;
  amount: MoneyString;
  method: string;
  reference: string;
  note: string;
  created_at: string;
}

export interface RepayResult {
  payment: CreditPayment;
  balance_after: MoneyString;
}

export interface StatementEntry {
  at: string;
  kind: 'charge' | 'repayment';
  ref: string;
  amount: MoneyString;
}

export interface CreditStatement {
  customer: Customer;
  credit_limit: string | null;
  outstanding: MoneyString;
  entries: StatementEntry[];
}

export function listRepayments() {
  return api.get<CreditPayment[]>('/api/v1/t/credit/repayments');
}

export function recordRepayment(input: {
  customer_id: string;
  amount: string;
  method: string;
  reference?: string;
  note?: string;
}) {
  return api.post<RepayResult>('/api/v1/t/credit/repayments', input);
}

export function statement(customerId: string) {
  return api.get<CreditStatement>(`/api/v1/t/credit/accounts/${customerId}/statement`);
}
