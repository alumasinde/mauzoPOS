<script lang="ts">
  // Inventory reports: stock valuation, movement totals, expiry exposure and
  // dead stock.
  import { onMount } from 'svelte';
  import { SvelteDate } from 'svelte/reactivity';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, DataTable, PageHeader, Select, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import type { Branch } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import {
    reportsApi,
    type DeadStockRow,
    type ExpiryRow,
    type InventoryReportKind,
    type MovementRow,
    type ValuationRow,
  } from '#lib/reports/api.ts';
  import FilterBar from '#lib/reports/FilterBar.svelte';

  type Tab = InventoryReportKind;
  let tab = $state<Tab>('valuation');
  let from = $state('');
  let until = $state('');
  let branchId = $state('');
  let days = $state('30');
  let branches = $state<Branch[]>([]);
  let loading = $state(true);

  let valuation = $state<ValuationRow[]>([]);
  let movements = $state<MovementRow[]>([]);
  let expiry = $state<ExpiryRow[]>([]);
  let dead = $state<DeadStockRow[]>([]);

  const tabs: [Tab, string][] = [
    ['valuation', 'Valuation'],
    ['movements', 'Movements'],
    ['expiry', 'Expiry'],
    ['dead_stock', 'Dead stock'],
  ];

  const valCols = [
    { key: 'product', label: 'Product' },
    { key: 'sku', label: 'SKU', width: '110px' },
    { key: 'variant', label: 'Variant', width: '110px' },
    { key: 'branch', label: 'Branch', width: '130px' },
    { key: 'qty', label: 'Qty', width: '90px', align: 'right' as const },
    { key: 'avg_cost', label: 'Avg cost', width: '110px', align: 'right' as const },
    { key: 'value', label: 'Value', width: '130px', align: 'right' as const },
  ];
  const movCols = [
    { key: 'product', label: 'Product' },
    { key: 'sku', label: 'SKU', width: '110px' },
    { key: 'received', label: 'Received', width: '90px', align: 'right' as const },
    { key: 'sold', label: 'Sold', width: '80px', align: 'right' as const },
    { key: 'returned', label: 'Returned', width: '90px', align: 'right' as const },
    { key: 'adjusted', label: 'Adjusted', width: '90px', align: 'right' as const },
    { key: 'wasted', label: 'Wasted', width: '80px', align: 'right' as const },
    { key: 'net', label: 'Net', width: '90px', align: 'right' as const },
  ];
  const expCols = [
    { key: 'product', label: 'Product' },
    { key: 'batch_no', label: 'Batch', width: '110px' },
    { key: 'branch', label: 'Branch', width: '130px' },
    { key: 'expiry', label: 'Expiry', width: '110px' },
    { key: 'days', label: 'Days', width: '70px', align: 'right' as const },
    { key: 'qty', label: 'Qty', width: '80px', align: 'right' as const },
    { key: 'value', label: 'Value', width: '120px', align: 'right' as const },
  ];
  const deadCols = [
    { key: 'product', label: 'Product' },
    { key: 'sku', label: 'SKU', width: '110px' },
    { key: 'branch', label: 'Branch', width: '130px' },
    { key: 'last_sale', label: 'Last sale', width: '120px' },
    { key: 'qty', label: 'Qty', width: '90px', align: 'right' as const },
    { key: 'value', label: 'Value', width: '120px', align: 'right' as const },
  ];

  function defaultRange() {
    const u = new SvelteDate();
    const f = new SvelteDate();
    f.setDate(f.getDate() - 29);
    until = u.toISOString().slice(0, 10);
    from = f.toISOString().slice(0, 10);
  }

  async function load() {
    loading = true;
    try {
      const f = { from, until, branch_id: branchId, days: Number(days) || 30 };
      if (tab === 'valuation') valuation = await reportsApi.valuation(f);
      else if (tab === 'movements') movements = await reportsApi.movements(f);
      else if (tab === 'expiry') expiry = await reportsApi.expiry(f);
      else dead = await reportsApi.deadStock(f);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load the report');
    } finally {
      loading = false;
    }
  }

  const valuationTotal = $derived(valuation.reduce((s, r) => s + Number(r.value), 0));

  onMount(async () => {
    defaultRange();
    branches = await api.get<Branch[]>('/api/v1/t/branches/accessible').catch(() => [] as Branch[]);
  });

  $effect(() => {
    void branch.id;
    void tab;
    void from;
    void until;
    void branchId;
    void days;
    void load();
  });
</script>

<PageHeader
  title="Inventory reports"
  icon="chart-bars"
  sub="Stock value, movement, expiry exposure and dead stock."
/>

<div class="tabs">
  {#each tabs as [t, label] (t)}
    <button class:active={tab === t} onclick={() => (tab = t)}>{label}</button>
  {/each}
</div>

<FilterBar
  {branches}
  bind:from
  bind:until
  bind:branchId
  exportName="inventory"
  exportExtra={{ report: tab, days: Number(days) || 30 }}
></FilterBar>

{#if tab === 'expiry' || tab === 'dead_stock'}
  <div class="days">
    <Select bind:value={days} aria-label="Look-ahead days">
      <option value="7">Next 7 days</option>
      <option value="14">Next 14 days</option>
      <option value="30">Next 30 days</option>
      <option value="60">Next 60 days</option>
      <option value="90">Next 90 days</option>
    </Select>
  </div>
{/if}

{#if tab === 'valuation'}
  <DataTable
    columns={valCols}
    rows={valuation}
    rowKey={(r) => r.sku + r.branch + r.variant}
    {loading}
    empty="No stock to value."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'avg_cost' || col.key === 'value'}{formatMoney(r[col.key])}
      {:else if col.key === 'product'}<strong>{r.product}</strong>
      {:else}{r[col.key as 'sku' | 'variant' | 'branch' | 'qty'] || '—'}{/if}
    {/snippet}
  </DataTable>
  <div class="foot">Total stock value: <strong>{formatMoney(String(valuationTotal))}</strong></div>
{:else if tab === 'movements'}
  <DataTable
    columns={movCols}
    rows={movements}
    rowKey={(r) => r.sku}
    {loading}
    empty="No stock movements in this window."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'net'}
        <Badge tone={Number(r.net) >= 0 ? 'success' : 'danger'}>{r.net}</Badge>
      {:else if col.key === 'product'}<strong>{r.product}</strong>
      {:else}{r[col.key as 'sku' | 'received' | 'sold' | 'returned' | 'adjusted' | 'wasted']}{/if}
    {/snippet}
  </DataTable>
{:else if tab === 'expiry'}
  <DataTable
    columns={expCols}
    rows={expiry}
    rowKey={(r) => r.sku + r.batch_no + r.branch}
    {loading}
    empty="Nothing expiring in this window."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'value'}{formatMoney(r.value)}
      {:else if col.key === 'expiry'}{formatDate(r.expiry)}
      {:else if col.key === 'days'}
        <Badge tone={r.days <= 7 ? 'danger' : r.days <= 30 ? 'warning' : 'neutral'}>{r.days}d</Badge>
      {:else}{r[col.key as 'product' | 'batch_no' | 'branch' | 'qty'] || '—'}{/if}
    {/snippet}
  </DataTable>
{:else}
  <DataTable
    columns={deadCols}
    rows={dead}
    rowKey={(r) => r.sku + r.branch + r.variant}
    {loading}
    empty="No dead stock."
  >
    {#snippet cell(r, col)}
      {#if col.key === 'value'}{formatMoney(r.value)}
      {:else if col.key === 'last_sale'}{r.last_sale ? formatDate(r.last_sale) : 'never'}
      {:else if col.key === 'product'}<strong>{r.product}</strong>
      {:else}{r[col.key as 'sku' | 'branch' | 'qty'] || '—'}{/if}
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
  .days {
    margin-bottom: var(--space-3);
  }
  .foot {
    text-align: right;
    margin-top: var(--space-3);
    font-size: var(--text-sm);
  }
</style>
