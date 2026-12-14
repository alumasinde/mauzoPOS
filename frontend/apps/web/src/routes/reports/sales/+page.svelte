<script lang="ts">
  // Sales reports: grouped views over the sales ledger plus the M-Pesa
  // reconciliation and consolidated branch comparison.
  import { onMount } from 'svelte';
  import { SvelteDate } from 'svelte/reactivity';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, DataTable, PageHeader, Select, StatCard, toast } from '@mauzo/ui';
  import { formatMoney } from '@mauzo/utils';
  import type { Branch } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import { reportsApi, type BranchRow, type MpesaReport, type SalesReport } from '#lib/reports/api.ts';
  import FilterBar from '#lib/reports/FilterBar.svelte';

  type Group = 'day' | 'product' | 'category' | 'cashier' | 'branch' | 'payment';
  type Tab = 'sales' | 'mpesa' | 'branches';

  let tab = $state<Tab>('sales');
  let groupBy = $state<Group>('day');
  let from = $state('');
  let until = $state('');
  let branchId = $state('');
  let branches = $state<Branch[]>([]);
  let loading = $state(true);

  let sales = $state<SalesReport | null>(null);
  let mpesa = $state<MpesaReport | null>(null);
  let branchRows = $state<BranchRow[]>([]);

  const canFinancial = $derived(auth.can('reports.financial.view'));

  const groupLabels: Record<Group, string> = {
    day: 'By day',
    product: 'By product',
    category: 'By category',
    cashier: 'By cashier',
    branch: 'By branch',
    payment: 'By payment method',
  };

  const salesCols = [
    { key: 'label', label: 'Group' },
    { key: 'detail', label: 'Detail' },
    { key: 'count', label: 'Sales', width: '80px', align: 'right' as const },
    { key: 'qty', label: 'Units', width: '80px', align: 'right' as const },
    { key: 'subtotal', label: 'Subtotal', width: '120px', align: 'right' as const },
    { key: 'discount', label: 'Discount', width: '110px', align: 'right' as const },
    { key: 'tax', label: 'Tax', width: '110px', align: 'right' as const },
    { key: 'total', label: 'Total', width: '130px', align: 'right' as const },
  ];

  const mpesaCols = [
    { key: 'day', label: 'Day' },
    { key: 'collections', label: 'Collections', width: '110px', align: 'right' as const },
    { key: 'collected', label: 'Collected', width: '130px', align: 'right' as const },
    { key: 'allocated', label: 'Allocated', width: '130px', align: 'right' as const },
    { key: 'unallocated', label: 'Unallocated', width: '130px', align: 'right' as const },
  ];

  const branchCols = [
    { key: 'branch', label: 'Branch' },
    { key: 'sales_count', label: 'Sales', width: '80px', align: 'right' as const },
    { key: 'sales_total', label: 'Total', width: '130px', align: 'right' as const },
    { key: 'tax', label: 'Tax', width: '110px', align: 'right' as const },
    { key: 'mpesa_collected', label: 'M-Pesa', width: '120px', align: 'right' as const },
    { key: 'stock_value', label: 'Stock value', width: '130px', align: 'right' as const },
    { key: 'low_stock', label: 'Low stock', width: '100px', align: 'right' as const },
  ];

  function defaultRange() {
    const u = new SvelteDate();
    const f = new SvelteDate();
    f.setDate(f.getDate() - 29);
    until = u.toISOString().slice(0, 10);
    from = f.toISOString().slice(0, 10);
  }

  async function load() {
    if (!from || !until) return;
    loading = true;
    try {
      const f = { from, until, branch_id: branchId };
      if (tab === 'sales') {
        sales = await reportsApi.sales({ ...f, group_by: groupBy });
      } else if (tab === 'mpesa') {
        mpesa = await reportsApi.mpesa(f);
      } else {
        branchRows = await reportsApi.branches(f);
      }
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load the report');
    } finally {
      loading = false;
    }
  }

  onMount(async () => {
    defaultRange();
    branches = await api.get<Branch[]>('/api/v1/t/branches/accessible').catch(() => [] as Branch[]);
  });

  $effect(() => {
    void branch.id;
    void tab;
    void groupBy;
    void from;
    void until;
    void branchId;
    void load();
  });
</script>

<PageHeader
  title="Sales reports"
  icon="chart"
  sub="Trading performance, M-Pesa reconciliation and branch comparison."
/>

<div class="tabs">
  <button class:active={tab === 'sales'} onclick={() => (tab = 'sales')}>Sales</button>
  {#if canFinancial}
    <button class:active={tab === 'mpesa'} onclick={() => (tab = 'mpesa')}>M-Pesa reconciliation</button>
    <button class:active={tab === 'branches'} onclick={() => (tab = 'branches')}>Branch comparison</button>
  {/if}
</div>

<FilterBar
  {branches}
  bind:from
  bind:until
  bind:branchId
  exportName={tab === 'sales' ? 'sales' : tab === 'mpesa' ? 'mpesa' : 'branches'}
  exportExtra={tab === 'sales' ? { group_by: groupBy } : {}}
/>

{#if tab === 'sales'}
  <div class="cards">
    <StatCard label="Sales" value={String(sales?.summary.count ?? 0)} icon="receipt" tone="blue" />
    <StatCard label="Net total" value={formatMoney(sales?.summary.total ?? '0')} icon="wallet" tone="green" />
    <StatCard label="Tax" value={formatMoney(sales?.summary.tax ?? '0')} icon="calculator" tone="blue" />
    <StatCard
      label="Discounts"
      value={formatMoney(sales?.summary.discount ?? '0')}
      icon="percent"
      tone="blue"
    />
    <StatCard
      label="Refunds"
      value={formatMoney(sales?.summary.refunds ?? '0')}
      icon="undo"
      tone={Number(sales?.summary.refunds ?? 0) > 0 ? 'red' : 'green'}
    />
  </div>

  <div class="groupby">
    <Select bind:value={groupBy} aria-label="Group by">
      {#each Object.entries(groupLabels) as [g, label] (g)}
        <option value={g}>{label}</option>
      {/each}
    </Select>
  </div>

  <DataTable
    columns={salesCols}
    rows={sales?.rows ?? []}
    rowKey={(r) => r.label + r.detail}
    {loading}
    empty="No sales in this window."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'subtotal' || col.key === 'discount' || col.key === 'tax' || col.key === 'total'}
        {formatMoney(r[col.key])}
      {:else if col.key === 'label'}
        <strong>{r.label}</strong>
      {:else}
        {r[col.key as 'detail' | 'count' | 'qty'] ?? '—'}
      {/if}
    {/snippet}
  </DataTable>
{:else if tab === 'mpesa'}
  <div class="cards">
    <StatCard label="Collected" value={formatMoney(mpesa?.collected ?? '0')} icon="wallet" tone="green" />
    <StatCard label="Collections" value={String(mpesa?.collections ?? 0)} icon="receipt" tone="blue" />
    <StatCard
      label="Allocated"
      value={formatMoney(mpesa?.allocated ?? '0')}
      icon="check-circle"
      tone="green"
    />
    <StatCard
      label="Unallocated"
      value={formatMoney(mpesa?.unallocated ?? '0')}
      icon="scale"
      tone={Number(mpesa?.unallocated ?? 0) > 0 ? 'red' : 'green'}
    />
    <StatCard label="Pending" value={String(mpesa?.pending ?? 0)} icon="clock" tone="blue" />
  </div>

  <DataTable
    columns={mpesaCols}
    rows={mpesa?.rows ?? []}
    rowKey={(r) => r.day}
    {loading}
    empty="No M-Pesa activity in this window."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'collected' || col.key === 'allocated'}
        {formatMoney(r[col.key])}
      {:else if col.key === 'unallocated'}
        <Badge tone={Number(r.unallocated) > 0 ? 'warning' : 'success'}>{formatMoney(r.unallocated)}</Badge>
      {:else}
        {r[col.key as 'day' | 'collections']}
      {/if}
    {/snippet}
  </DataTable>
{:else}
  <DataTable columns={branchCols} rows={branchRows} rowKey={(r) => r.branch} {loading} empty="No branches.">
    {#snippet cell(r, col)}
      {#if col.key === 'sales_total' || col.key === 'tax' || col.key === 'mpesa_collected' || col.key === 'stock_value'}
        {formatMoney(r[col.key])}
      {:else if col.key === 'low_stock'}
        <Badge tone={r.low_stock > 0 ? 'warning' : 'success'}>{r.low_stock}</Badge>
      {:else if col.key === 'branch'}
        <strong>{r.branch}</strong>
      {:else}
        {r[col.key as 'sales_count']}
      {/if}
    {/snippet}
  </DataTable>
{/if}

<style>
  .tabs {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .tabs button {
    padding: 0.45rem 0.9rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    cursor: pointer;
  }
  .tabs button.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: #fff;
    font-weight: 600;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .groupby {
    margin-bottom: var(--space-3);
  }
</style>
