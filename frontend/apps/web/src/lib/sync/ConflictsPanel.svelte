<script lang="ts">
  // Offline sales the server recorded but flagged: what happened, the sale,
  // and a resolve action with a required note.
  import { Badge, Button, DataTable, Pager, Select, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { ApiError } from '@mauzo/api-client';
  import { auth } from '#lib/auth.svelte.ts';
  import { KIND_LABELS, syncApi, type ConflictKind, type SyncConflict } from './api.ts';
  import NoteModal from './NoteModal.svelte';

  let { onchanged }: { onchanged: () => void } = $props();

  let rows = $state<SyncConflict[]>([]);
  let total = $state(0);
  let page = $state(1);
  let status = $state('open');
  let kind = $state('');
  let loading = $state(true);
  let resolving = $state<SyncConflict | null>(null);
  let busy = $state(false);
  let open = $state<string | null>(null);

  const canManage = $derived(auth.can('terminals.sync.manage'));
  const columns = [
    { key: 'when', label: 'Flagged', width: '150px' },
    { key: 'kind', label: 'Type', width: '160px' },
    { key: 'summary', label: 'What happened' },
    { key: 'sale', label: 'Sale', width: '150px' },
    { key: 'till', label: 'Till', width: '140px' },
    { key: 'action', label: '', width: '120px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      const res = await syncApi.conflicts(status, kind, page);
      rows = res.items ?? [];
      total = res.total;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load conflicts');
    } finally {
      loading = false;
    }
  }

  async function resolve(note: string) {
    if (!resolving) return;
    busy = true;
    try {
      await syncApi.resolve(resolving.id, note);
      toast.success('Conflict resolved.');
      resolving = null;
      await load();
      onchanged();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not resolve');
    } finally {
      busy = false;
    }
  }

  function detailLines(c: SyncConflict): string[] {
    const d = c.details ?? {};
    const out: string[] = [];
    if (Array.isArray(d['lines'])) {
      for (const l of d['lines'] as Record<string, string>[])
        out.push(
          `${l['product']} × ${l['qty']}: till ${formatMoney(l['till_price'] ?? '0')}, now ${formatMoney(l['server_price'] ?? '0')}`,
        );
    }
    for (const [k, v] of Object.entries(d))
      if (k !== 'lines' && v !== '' && v !== null) out.push(`${k.replaceAll('_', ' ')}: ${String(v)}`);
    return out;
  }

  $effect(() => {
    void status;
    void kind;
    void page;
    void load();
  });
</script>

<div class="filters">
  <Select bind:value={status} onchange={() => (page = 1)}>
    <option value="open">Open</option>
    <option value="resolved">Resolved</option>
    <option value="all">All</option>
  </Select>
  <Select bind:value={kind} onchange={() => (page = 1)}>
    <option value="">All types</option>
    {#each Object.entries(KIND_LABELS) as [k, label] (k)}<option value={k}>{label}</option>{/each}
  </Select>
</div>

<DataTable
  {columns}
  {rows}
  rowKey={(c) => c.id}
  {loading}
  empty={status === 'open' ? 'Nothing to review — offline sales matched the server.' : 'No conflicts.'}
  onrowclick={(c) => (open = open === c.id ? null : c.id)}
>
  {#snippet cell(c: SyncConflict, col)}
    {#if col.key === 'when'}{formatDate(c.created_at)}
    {:else if col.key === 'kind'}
      <Badge tone={c.kind === 'oversold' || c.kind === 'mpesa_unverified' ? 'danger' : 'warning'}>
        {KIND_LABELS[c.kind as ConflictKind] ?? c.kind}
      </Badge>
    {:else if col.key === 'summary'}
      {c.summary}
      {#if open === c.id}
        <ul class="details">
          {#each detailLines(c) as line, i (i)}<li>{line}</li>{/each}
          {#if c.status === 'resolved'}
            <li class="res">
              Resolved by {c.resolved_by || '—'}
              {c.resolved_at ? formatDate(c.resolved_at) : ''}: {c.resolution_note}
            </li>
          {/if}
        </ul>
      {/if}
    {:else if col.key === 'sale'}
      {#if c.receipt_no}<strong>#{c.receipt_no}</strong><small>
          {formatMoney(c.sale_total)}
        </small>{:else}—{/if}
    {:else if col.key === 'till'}{c.terminal_name || '—'}<small>{c.branch_name}</small>
    {:else if col.key === 'action'}
      {#if c.status === 'open' && canManage}
        <Button
          size="sm"
          variant="secondary"
          onclick={(e) => {
            e.stopPropagation();
            resolving = c;
          }}
        >
          Resolve
        </Button>
      {:else if c.status === 'resolved'}<Badge tone="success">Resolved</Badge>{/if}
    {/if}
  {/snippet}
</DataTable>

<Pager {page} {total} perPage={25} onpage={(p) => (page = p)} />

{#if resolving}
  <NoteModal
    title="Resolve: {KIND_LABELS[resolving.kind] ?? resolving.kind}"
    prompt={resolving.summary}
    action="Mark resolved"
    {busy}
    onconfirm={resolve}
    onclose={() => (resolving = null)}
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
  .details {
    margin: var(--space-2) 0 0;
    padding-left: var(--space-4);
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
  .details .res {
    color: var(--color-success, inherit);
  }
</style>
