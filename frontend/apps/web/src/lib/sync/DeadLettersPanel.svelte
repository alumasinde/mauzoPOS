<script lang="ts">
  // Uploads the server refused. Fix the cause (re-activate a product, a
  // cashier, raise a limit) then Retry — the sale is replayed as the till
  // sent it — or Dismiss with a note if it was handled another way.
  import { Badge, Button, DataTable, Pager, Select, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { ApiError } from '@mauzo/api-client';
  import { auth } from '#lib/auth.svelte.ts';
  import { syncApi, type DeadLetter } from './api.ts';
  import NoteModal from './NoteModal.svelte';

  let { onchanged }: { onchanged: () => void } = $props();

  let rows = $state<DeadLetter[]>([]);
  let total = $state(0);
  let page = $state(1);
  let status = $state('open');
  let loading = $state(true);
  let retrying = $state('');
  let dismissing = $state<DeadLetter | null>(null);
  let busy = $state(false);

  const canManage = $derived(auth.can('terminals.sync.manage'));
  const columns = [
    { key: 'sold', label: 'Sold', width: '150px' },
    { key: 'sale', label: 'Sale' },
    { key: 'error', label: 'Why it was refused' },
    { key: 'till', label: 'Till', width: '140px' },
    { key: 'action', label: '', width: '190px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      const res = await syncApi.deadLetters(status, page);
      rows = res.items ?? [];
      total = res.total;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load refused uploads');
    } finally {
      loading = false;
    }
  }

  async function retry(d: DeadLetter) {
    retrying = d.id;
    try {
      const r = await syncApi.retry(d.id);
      if (r.status === 'accepted' || r.status === 'duplicate') {
        toast.success(r.receipt_no ? `Recorded as receipt #${r.receipt_no}.` : 'Sale recorded.');
      } else if (r.status === 'retry') {
        toast.error('The server could not record it right now — try again shortly.');
      } else {
        toast.error(`Still refused: ${r.message || r.code}`);
      }
      await load();
      onchanged();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Retry failed');
    } finally {
      retrying = '';
    }
  }

  async function dismiss(note: string) {
    if (!dismissing) return;
    busy = true;
    try {
      await syncApi.dismiss(dismissing.id, note);
      toast.success('Dismissed.');
      dismissing = null;
      await load();
      onchanged();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not dismiss');
    } finally {
      busy = false;
    }
  }

  $effect(() => {
    void status;
    void page;
    void load();
  });
</script>

<div class="filters">
  <Select bind:value={status} onchange={() => (page = 1)}>
    <option value="open">Open</option>
    <option value="resolved">Recorded later</option>
    <option value="dismissed">Dismissed</option>
    <option value="all">All</option>
  </Select>
</div>

<DataTable
  {columns}
  {rows}
  rowKey={(d) => d.id}
  {loading}
  empty={status === 'open' ? 'No refused uploads.' : 'Nothing here.'}
>
  {#snippet cell(d: DeadLetter, col)}
    {#if col.key === 'sold'}
      {d.sale?.sold_at ? formatDate(d.sale.sold_at) : formatDate(d.first_seen_at)}
      {#if d.sale?.offline}<small>sold offline</small>{/if}
    {:else if col.key === 'sale'}
      {#if d.sale}
        <strong>{formatMoney(d.sale.paid)}</strong>
        <small>
          {d.sale.lines} line{d.sale.lines === 1 ? '' : 's'} · {d.sale.methods || '—'} · {d.sale.cashier ||
            'unknown cashier'}
        </small>
      {:else}<span class="muted">Unreadable payload</span>{/if}
    {:else if col.key === 'error'}
      <span class="err" title={d.error_message}>{d.error_message || d.error_code}</span>
      <small>{d.attempts} attempt{d.attempts === 1 ? '' : 's'} · last {formatDate(d.last_seen_at)}</small>
      {#if d.status !== 'open' && d.resolution_note}<small>
          {d.resolution_note}{d.resolved_by ? ` — ${d.resolved_by}` : ''}
        </small>{/if}
    {:else if col.key === 'till'}{d.terminal_name}<small>{d.branch_name}</small>
    {:else if col.key === 'action'}
      {#if d.status === 'open' && canManage}
        <div class="acts">
          <Button size="sm" loading={retrying === d.id} onclick={() => retry(d)}>Retry</Button>
          <Button size="sm" variant="ghost" onclick={() => (dismissing = d)}>Dismiss</Button>
        </div>
      {:else if d.status === 'resolved'}<Badge tone="success">Recorded</Badge>
      {:else if d.status === 'dismissed'}<Badge tone="neutral">Dismissed</Badge>{/if}
    {/if}
  {/snippet}
</DataTable>

<Pager {page} {total} perPage={25} onpage={(p) => (page = p)} />

{#if dismissing}
  <NoteModal
    title="Dismiss refused sale"
    prompt="The sale will not be recorded. Say how it was handled (e.g. re-entered by hand as receipt #1234)."
    action="Dismiss"
    {busy}
    onconfirm={dismiss}
    onclose={() => (dismissing = null)}
  />
{/if}

<style>
  .filters {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  small {
    display: block;
    color: var(--color-text-muted);
    font-size: var(--text-xs);
  }
  .err {
    color: var(--color-danger);
  }
  .muted {
    color: var(--color-text-muted);
  }
  .acts {
    display: inline-flex;
    gap: var(--space-1);
  }
</style>
