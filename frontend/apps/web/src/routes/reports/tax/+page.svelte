<script lang="ts">
  // VAT report: taxable sales split by rate band for KRA filing.
  import { onMount } from 'svelte';
  import { SvelteDate } from 'svelte/reactivity';
  import { ApiError } from '@mauzo/api-client';
  import { DataTable, PageHeader, StatCard, toast } from '@mauzo/ui';
  import { formatMoney } from '@mauzo/utils';
  import type { Branch } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import { reportsApi, type TaxReport } from '#lib/reports/api.ts';
  import FilterBar from '#lib/reports/FilterBar.svelte';

  let from = $state('');
  let until = $state('');
  let branchId = $state('');
  let branches = $state<Branch[]>([]);
  let loading = $state(true);
  let report = $state<TaxReport | null>(null);

  const columns = [
    { key: 'rate', label: 'VAT rate', width: '110px' },
    { key: 'sales', label: 'Sales', width: '90px', align: 'right' as const },
    { key: 'qty', label: 'Units', width: '90px', align: 'right' as const },
    { key: 'taxable', label: 'Taxable (net)', width: '150px', align: 'right' as const },
    { key: 'tax', label: 'VAT', width: '140px', align: 'right' as const },
    { key: 'gross', label: 'Gross', width: '150px', align: 'right' as const },
  ];

  function defaultRange() {
    const u = new SvelteDate();
    const f = new SvelteDate();
    f.setDate(1); // VAT periods run per calendar month
    until = u.toISOString().slice(0, 10);
    from = f.toISOString().slice(0, 10);
  }

  async function load() {
    if (!from || !until) return;
    loading = true;
    try {
      report = await reportsApi.tax({ from, until, branch_id: branchId });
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
    void from;
    void until;
    void branchId;
    void load();
  });
</script>

<PageHeader
  title="Tax report"
  icon="calculator"
  sub="VAT collected per rate band, for the monthly KRA return."
/>

<FilterBar {branches} bind:from bind:until bind:branchId exportName="tax" />

<div class="cards">
  <StatCard label="Taxable (net)" value={formatMoney(report?.taxable ?? '0')} icon="receipt" tone="blue" />
  <StatCard label="VAT due" value={formatMoney(report?.tax ?? '0')} icon="calculator" tone="green" />
  <StatCard label="Gross sales" value={formatMoney(report?.gross ?? '0')} icon="wallet" tone="blue" />
</div>

<DataTable
  {columns}
  rows={report?.rows ?? []}
  rowKey={(r) => r.rate}
  {loading}
  empty="No taxable sales in this window."
>
  {#snippet cell(r, col)}
    {#if col.key === 'rate'}<strong>{r.rate}</strong>
    {:else if col.key === 'taxable' || col.key === 'tax' || col.key === 'gross'}
      {formatMoney(r[col.key])}
    {:else}
      {r[col.key as 'sales' | 'qty']}
    {/if}
  {/snippet}
</DataTable>

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
</style>
