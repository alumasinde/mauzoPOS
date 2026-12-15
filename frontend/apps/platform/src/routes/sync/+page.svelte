<script lang="ts">
  // Platform-wide offline sync view: every active till, in any business,
  // with unsent or refused sales, open conflicts, or no contact for a day.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, DataTable, toast } from '@mauzo/ui';
  import { formatDate } from '@mauzo/utils';
  import { analyticsApi, type TillHealth } from '#lib/analytics/api.ts';

  let rows = $state<TillHealth[]>([]);
  let loading = $state(true);

  const columns = [
    { key: 'tenant', label: 'Business' },
    { key: 'till', label: 'Till' },
    { key: 'seen', label: 'Last seen', width: '160px' },
    { key: 'queue', label: 'Waiting / failing', width: '150px' },
    { key: 'review', label: 'To review', width: '160px' },
    { key: 'error', label: 'Last error' },
  ];

  async function load() {
    try {
      rows = (await analyticsApi.tills()) ?? [];
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load tills');
    } finally {
      loading = false;
    }
  }
  onMount(() => {
    void load();
    const t = setInterval(() => void load(), 30_000);
    return () => clearInterval(t);
  });

  const stale = (iso: string | null) => !iso || Date.now() - Date.parse(iso) > 24 * 3600_000;
</script>

<section class="head">
  <h1>Offline sync</h1>
  <p class="muted">
    Tills across every business that need attention. Each business resolves conflicts and refused uploads on
    its own Offline sync page; this view is for support.
  </p>
</section>

<DataTable
  {columns}
  {rows}
  rowKey={(r) => `${r.slug}/${r.branch}/${r.terminal}`}
  {loading}
  empty="Every till is in sync."
>
  {#snippet cell(r: TillHealth, col)}
    {#if col.key === 'tenant'}
      <strong>{r.tenant}</strong><small>{r.slug}</small>
    {:else if col.key === 'till'}
      {r.terminal}<small>{r.branch}{r.app_version ? ` · v${r.app_version}` : ''}</small>
    {:else if col.key === 'seen'}
      {#if stale(r.last_seen_at)}<Badge tone="warning">
          {r.last_seen_at ? formatDate(r.last_seen_at) : 'never'}
        </Badge>
      {:else}{formatDate(r.last_seen_at!)}{/if}
    {:else if col.key === 'queue'}
      {r.pending} / <span class:bad={r.failed > 0}>{r.failed}</span>
      {#if r.oldest_pending_at}<small>oldest {formatDate(r.oldest_pending_at)}</small>{/if}
    {:else if col.key === 'review'}
      {#if r.open_dead_letters}<Badge tone="danger">{r.open_dead_letters} refused</Badge>{/if}
      {#if r.open_conflicts}<Badge tone="warning">{r.open_conflicts} conflicts</Badge>{/if}
      {#if !r.open_dead_letters && !r.open_conflicts}<span class="muted">-</span>{/if}
    {:else if col.key === 'error'}
      <span class="err" title={r.last_error}>{r.last_error || '-'}</span>
    {/if}
  {/snippet}
</DataTable>

<style>
  .head h1 {
    margin: 0 0 var(--space-1);
  }
  .head {
    margin-bottom: var(--space-4);
  }
  .muted {
    color: var(--color-text-muted);
  }
  small {
    display: block;
    color: var(--color-text-muted);
  }
  .bad {
    color: var(--color-danger);
    font-weight: 600;
  }
  .err {
    display: block;
    max-width: 360px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--color-text-muted);
  }
</style>
