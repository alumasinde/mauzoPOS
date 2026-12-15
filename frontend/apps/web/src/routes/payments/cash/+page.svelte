<script lang="ts">
  // Cash management - the money-in-the-drawer view: which tills hold cash
  // right now, what came in by method today, and every drawer movement.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, DataTable, PageHeader, StatCard, toast } from '@mauzo/ui';
  import { dayISO, formatDate, formatMoney } from '@mauzo/utils';
  import {
    shiftsApi,
    type MethodTotal,
    type MovementRow,
    type Shift,
    type ShiftSummary,
  } from '#lib/shifts/api.ts';
  import ShiftDetail from '#lib/shifts/ShiftDetail.svelte';
  import { branch } from '#lib/branch.svelte.ts';

  let summary = $state<ShiftSummary | null>(null);
  let open = $state<Shift[]>([]);
  let methods = $state<MethodTotal[]>([]);
  let moves = $state<MovementRow[]>([]);
  let loading = $state(true);
  let detail = $state<Shift | null>(null);

  const cashToday = $derived(methods.find((m) => m.method === 'cash')?.total ?? '0');

  const drawerCols = [
    { key: 'till', label: 'Till' },
    { key: 'cashier', label: 'Cashier' },
    { key: 'branch', label: 'Branch' },
    { key: 'opened', label: 'Opened', width: '150px' },
    { key: 'float', label: 'Float', width: '110px', align: 'right' as const },
  ];
  const methodCols = [
    { key: 'method', label: 'Method' },
    { key: 'count', label: 'Payments', width: '90px', align: 'right' as const },
    { key: 'total', label: 'Collected', width: '130px', align: 'right' as const },
  ];
  const moveCols = [
    { key: 'at', label: 'When', width: '150px' },
    { key: 'kind', label: 'Kind', width: '120px' },
    { key: 'amount', label: 'Amount', width: '120px', align: 'right' as const },
    { key: 'reason', label: 'Reason' },
    { key: 'drawer', label: 'Drawer' },
    { key: 'by', label: 'By' },
  ];

  async function load() {
    loading = true;
    try {
      const d = dayISO();
      const [sum, openList, mtd, mv] = await Promise.all([
        shiftsApi.summary(),
        shiftsApi.list({ status: 'open' }, 1),
        shiftsApi.methodTotals(d, d),
        shiftsApi.movements(50),
      ]);
      summary = sum;
      open = openList.items ?? [];
      methods = mtd;
      moves = mv ?? [];
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load cash position');
    } finally {
      loading = false;
    }
  }

  function moveTone(k: string): 'success' | 'danger' | 'neutral' {
    return k === 'cash_in' ? 'success' : k === 'cash_out' ? 'danger' : 'neutral';
  }

  onMount(load);
  $effect(() => {
    void branch.id;
    void load();
  });
</script>

<PageHeader
  title="Cash management"
  icon="wallet"
  sub="Cash in drawers, collections by method and drawer movements."
/>

<div class="cards">
  <StatCard label="Drawers open" value={String(summary?.open_count ?? 0)} icon="drawer" tone="blue" />
  <StatCard
    label="Expected in drawers"
    value={formatMoney(summary?.expected_open ?? '0')}
    icon="wallet"
    tone="blue"
  />
  <StatCard label="Cash collected today" value={formatMoney(cashToday)} icon="cash" tone="green" />
  <StatCard
    label="Variance today"
    value={formatMoney(summary?.variance_today ?? '0')}
    icon="scale"
    tone={Number(summary?.variance_today ?? 0) === 0 ? 'green' : 'red'}
  />
</div>

<h3 class="sect">Open drawers</h3>
<DataTable
  columns={drawerCols}
  rows={open}
  rowKey={(s) => s.id}
  {loading}
  empty="No tills are open right now."
  onrowclick={(s) => (detail = s)}
>
  {#snippet cell(s: Shift, col)}
    {#if col.key === 'till'}<strong>{s.terminal}</strong>
    {:else if col.key === 'cashier'}{s.opened_by_name}
    {:else if col.key === 'branch'}{s.branch}
    {:else if col.key === 'opened'}{formatDate(s.opened_at)}
    {:else if col.key === 'float'}{formatMoney(s.float)}
    {/if}
  {/snippet}
</DataTable>

<div class="split">
  <section>
    <h3 class="sect">Collections today</h3>
    <DataTable
      columns={methodCols}
      rows={methods}
      rowKey={(m) => m.method}
      {loading}
      empty="No payments taken today."
    >
      {#snippet cell(m: MethodTotal, col)}
        {#if col.key === 'method'}<strong>{m.method}</strong>
        {:else if col.key === 'count'}{m.count}
        {:else if col.key === 'total'}{formatMoney(m.total)}
        {/if}
      {/snippet}
    </DataTable>
  </section>
  <section>
    <h3 class="sect">Drawer activity</h3>
    <DataTable
      columns={moveCols}
      rows={moves}
      rowKey={(m) => m.id}
      {loading}
      empty="No cash movements yet - floats, drops and pickups appear here."
    >
      {#snippet cell(m: MovementRow, col)}
        {#if col.key === 'at'}{formatDate(m.created_at)}
        {:else if col.key === 'kind'}
          <Badge tone={moveTone(m.kind)}>{m.kind.replace('_', ' ')}</Badge>
        {:else if col.key === 'amount'}
          {m.kind === 'cash_out' ? '-' : '+'}{formatMoney(m.amount)}
        {:else if col.key === 'reason'}{m.reason || '-'}
        {:else if col.key === 'drawer'}
          {m.cashier ? `${m.cashier} · ${m.terminal}` : m.terminal}
          {#if m.branch}<span class="dim"> ({m.branch})</span>{/if}
        {:else if col.key === 'by'}{m.created_by_name}
        {/if}
      {/snippet}
    </DataTable>
  </section>
</div>

{#if detail}
  <ShiftDetail shift={detail} onclose={() => (detail = null)} onchanged={load} />
{/if}

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
    gap: var(--sp-3);
    margin-bottom: var(--sp-4);
  }
  .split {
    display: grid;
    grid-template-columns: minmax(280px, 1fr) minmax(320px, 2fr);
    gap: var(--sp-4);
    margin-top: var(--sp-4);
  }
  @media (max-width: 900px) {
    .split {
      grid-template-columns: 1fr;
    }
  }
  .sect {
    margin: 0 0 var(--sp-2);
    font-size: var(--text-lg);
    color: var(--color-text);
  }
  .dim {
    color: var(--color-text-muted);
  }
  h3.sect:first-of-type {
    margin-top: var(--sp-4);
  }
</style>
