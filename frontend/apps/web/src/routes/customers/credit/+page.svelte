<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import type { Customer } from '@mauzo/types';
  import { Badge, Button, DataTable, Modal, Select, TextField, toast, PageHeader } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import {
    listRepayments,
    recordRepayment,
    statement,
    type CreditPayment,
    type CreditStatement,
  } from '#lib/credit/api.ts';

  let tab = $state<'accounts' | 'repayments'>('accounts');
  let customers = $state<Customer[]>([]);
  let repayments = $state<CreditPayment[]>([]);
  let loading = $state(true);

  const canPay = $derived(auth.can('credit.payment.create'));

  // Accounts: customers with a limit set or a non-zero balance.
  const accounts = $derived(
    customers.filter((c) => c.credit_limit != null || Number(c.credit_balance) !== 0),
  );

  let payTarget = $state<Customer | null>(null);
  let pay = $state({ amount: '', method: 'cash', reference: '', note: '' });
  let paying = $state(false);

  let st = $state<CreditStatement | null>(null);

  const accountCols = [
    { key: 'name', label: 'Customer' },
    { key: 'phone', label: 'Phone', width: '140px' },
    { key: 'balance', label: 'Balance', width: '140px', align: 'right' as const },
    { key: 'limit', label: 'Limit', width: '140px', align: 'right' as const },
    { key: 'used', label: 'Used', width: '80px', align: 'right' as const },
    { key: 'actions', label: '', width: '190px', align: 'right' as const },
  ];
  const repayCols = [
    { key: 'at', label: 'When', width: '150px' },
    { key: 'customer', label: 'Customer' },
    { key: 'method', label: 'Method', width: '100px' },
    { key: 'ref', label: 'Reference' },
    { key: 'amount', label: 'Amount', width: '130px', align: 'right' as const },
  ];

  function usedPct(c: Customer): string {
    const lim = Number(c.credit_limit ?? 0);
    if (!lim) return '-';
    return `${((Number(c.credit_balance) / lim) * 100).toFixed(0)}%`;
  }

  async function load() {
    loading = true;
    try {
      const [cs, ps] = await Promise.all([
        api.get<Customer[]>('/api/v1/t/customers?all=1'),
        listRepayments().catch(() => [] as CreditPayment[]),
      ]);
      customers = cs;
      repayments = ps;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load credit accounts');
    } finally {
      loading = false;
    }
  }

  function openPay(c: Customer) {
    payTarget = c;
    pay = { amount: '', method: 'cash', reference: '', note: '' };
  }

  async function savePayment() {
    if (!payTarget) return;
    paying = true;
    try {
      const r = await recordRepayment({
        customer_id: payTarget.id,
        amount: pay.amount,
        method: pay.method,
        reference: pay.reference,
        note: pay.note,
      });
      toast.success(`Repayment recorded - balance ${formatMoney(r.balance_after)}`);
      payTarget = null;
      load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Repayment failed');
    } finally {
      paying = false;
    }
  }

  async function openStatement(c: Customer) {
    try {
      st = await statement(c.id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load statement');
    }
  }

  // Entries arrive oldest-first with signed amounts; run the balance.
  function running(st: CreditStatement): (CreditStatement['entries'][number] & { bal: number })[] {
    let bal = 0;
    return st.entries.map((e) => ({ ...e, bal: (bal += Number(e.amount)) }));
  }

  onMount(load);
</script>

<PageHeader title="Credit accounts" icon="wallet" sub="Customer credit balances, repayments and statements" />

<div class="tabs">
  <button class:active={tab === 'accounts'} onclick={() => (tab = 'accounts')}>
    Accounts ({accounts.length})
  </button>
  <button class:active={tab === 'repayments'} onclick={() => (tab = 'repayments')}>Recent repayments</button>
</div>

{#if tab === 'accounts'}
  <DataTable
    columns={accountCols}
    rows={accounts}
    rowKey={(c) => c.id}
    {loading}
    empty="No customers with credit."
  >
    {#snippet cell(c: Customer, col)}
      {#if col.key === 'name'}
        <strong>{c.name}</strong>{#if c.code}<span class="dim"> · {c.code}</span>{/if}
      {:else if col.key === 'phone'}{c.phone || '-'}
      {:else if col.key === 'balance'}
        <span class="num owed">{formatMoney(c.credit_balance)}</span>
      {:else if col.key === 'limit'}
        <span class="num">{c.credit_limit ? formatMoney(c.credit_limit) : '-'}</span>
      {:else if col.key === 'used'}
        <span class="num">{usedPct(c)}</span>
      {:else if col.key === 'actions'}
        <span class="actions">
          <Button size="sm" variant="ghost" onclick={() => openStatement(c)}>Statement</Button>
          {#if canPay && Number(c.credit_balance) > 0}
            <Button size="sm" onclick={() => openPay(c)}>Repay</Button>
          {/if}
        </span>
      {/if}
    {/snippet}
  </DataTable>
{:else}
  <DataTable
    columns={repayCols}
    rows={repayments}
    rowKey={(p) => p.public_id}
    {loading}
    empty="No repayments recorded yet."
  >
    {#snippet cell(p: CreditPayment, col)}
      {#if col.key === 'at'}<span class="dim">{formatDate(p.created_at)}</span>
      {:else if col.key === 'customer'}<strong>{p.customer_name ?? p.customer_id}</strong>
      {:else if col.key === 'method'}<Badge tone="info">{p.method}</Badge>
      {:else if col.key === 'ref'}{p.reference || '-'}{#if p.note}<div class="dim">{p.note}</div>{/if}
      {:else if col.key === 'amount'}<span class="num">{formatMoney(p.amount)}</span>
      {/if}
    {/snippet}
  </DataTable>
{/if}

<Modal
  open={payTarget !== null}
  title="Record repayment - {payTarget?.name ?? ''}"
  onclose={() => (payTarget = null)}
>
  <div class="grid">
    <TextField
      label="Amount (KSh) *"
      bind:value={pay.amount}
      placeholder={payTarget?.credit_balance ?? '0.00'}
    />
    <label class="fld">
      <span>Method</span>
      <Select bind:value={pay.method}>
        {#each ['cash', 'mpesa', 'card', 'bank'] as m (m)}<option value={m}>{m}</option>{/each}
      </Select>
    </label>
    <TextField label="Reference" bind:value={pay.reference} placeholder="slip / M-Pesa code" />
    <TextField label="Note" bind:value={pay.note} />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (payTarget = null)}>Cancel</Button>
    <Button variant="primary" disabled={paying || !Number(pay.amount)} onclick={savePayment}>Record</Button>
  {/snippet}
</Modal>

<Modal open={st !== null} title="Statement - {st?.customer.name ?? ''}" size="lg" onclose={() => (st = null)}>
  {#if st}
    <div class="summary">
      <div>
        <span class="dim">Outstanding</span><strong class="owed">{formatMoney(st.outstanding)}</strong>
      </div>
      <div>
        <span class="dim">Limit</span><strong>
          {st.credit_limit ? formatMoney(st.credit_limit) : 'none'}
        </strong>
      </div>
    </div>
    {#if st.entries.length === 0}
      <p class="dim">No credit activity yet.</p>
    {:else}
      <table class="lines">
        <thead>
          <tr><th>When</th><th>Kind</th><th>Ref</th><th class="r">Amount</th><th class="r">Balance</th></tr>
        </thead>
        <tbody>
          {#each running(st) as e (e.at + e.ref)}
            <tr>
              <td class="dim">{formatDate(e.at)}</td>
              <td><Badge tone={e.kind === 'charge' ? 'warning' : 'success'}>{e.kind}</Badge></td>
              <td>{e.ref}</td>
              <td class="r num">{formatMoney(e.amount)}</td>
              <td class="r num">{formatMoney(String(e.bal))}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {/if}
</Modal>

<style>
  .tabs {
    display: flex;
    gap: 0.4rem;
    margin-bottom: 1rem;
  }
  .tabs button {
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    color: var(--color-text);
    border-radius: 999px;
    padding: 0.3rem 0.9rem;
    font-size: 0.85rem;
    cursor: pointer;
  }
  .tabs button.active {
    background: var(--color-primary);
    color: #fff;
    border-color: var(--color-primary);
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }
  .summary {
    display: flex;
    gap: 2rem;
    margin-bottom: 1rem;
  }
  .summary > div {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .owed {
    color: var(--color-warn, var(--color-danger));
  }
  .dim {
    color: var(--color-text-muted);
    font-size: 0.8rem;
  }
  .actions {
    display: inline-flex;
    gap: 0.4rem;
  }
  table.lines {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
  }
  table.lines th,
  table.lines td {
    padding: 0.35rem 0.4rem;
    border-bottom: 1px solid var(--color-border);
    text-align: left;
  }
  table.lines th.r,
  table.lines td.r {
    text-align: right;
  }
</style>
