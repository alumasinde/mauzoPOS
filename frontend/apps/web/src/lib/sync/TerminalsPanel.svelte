<script lang="ts">
  // Per-till sync health: online state, sales waiting in the till's outbox,
  // refused uploads, catalog freshness and app version.
  import { Badge, DataTable, StatusDot } from '@mauzo/ui';
  import { ago, type TerminalHealth } from './api.ts';

  let { rows, loading }: { rows: TerminalHealth[]; loading: boolean } = $props();

  const columns = [
    { key: 'till', label: 'Till' },
    { key: 'health', label: 'Health', width: '150px' },
    { key: 'seen', label: 'Last seen', width: '140px' },
    { key: 'outbox', label: 'Waiting to upload' },
    { key: 'review', label: 'To review', width: '170px' },
    { key: 'catalog', label: 'Catalog synced', width: '140px' },
    { key: 'version', label: 'Version', width: '90px' },
  ];

  const HEALTH: Record<
    TerminalHealth['health'],
    { tone: 'success' | 'warning' | 'danger' | 'neutral'; label: string }
  > = {
    healthy: { tone: 'success', label: 'Healthy' },
    offline: { tone: 'neutral', label: 'Offline' },
    backlog: { tone: 'warning', label: 'Backlog' },
    attention: { tone: 'danger', label: 'Needs attention' },
    not_activated: { tone: 'neutral', label: 'Not activated' },
  };
</script>

<DataTable
  {columns}
  {rows}
  rowKey={(t) => t.id}
  {loading}
  empty="No POS terminals yet - add one under POS terminals."
>
  {#snippet cell(t: TerminalHealth, col)}
    {#if col.key === 'till'}
      <strong>{t.name}</strong><small>{t.branch_name}</small>
    {:else if col.key === 'health'}
      <Badge tone={HEALTH[t.health].tone}>{HEALTH[t.health].label}</Badge>
    {:else if col.key === 'seen'}
      <StatusDot status={t.online ? 'ok' : 'unknown'} label={t.online ? 'Online' : ago(t.last_seen_at)} />
    {:else if col.key === 'outbox'}
      {#if t.pending > 0}
        <b>{t.pending}</b> sale{t.pending === 1 ? '' : 's'}
        <small>
          oldest {ago(t.oldest_pending_at)}{t.reported_at ? ` · reported ${ago(t.reported_at)}` : ''}
        </small>
        {#if t.last_error}<small class="err" title={t.last_error}>{t.last_error}</small>{/if}
      {:else}
        <span class="muted">Empty</span>
        {#if t.last_upload_at}<small>last upload {ago(t.last_upload_at)}</small>{/if}
      {/if}
    {:else if col.key === 'review'}
      {#if t.open_dead_letters > 0}<Badge tone="danger">{t.open_dead_letters} refused</Badge>{/if}
      {#if t.open_conflicts > 0}<Badge tone="warning">{t.open_conflicts} conflicts</Badge>{/if}
      {#if t.open_dead_letters === 0 && t.open_conflicts === 0}<span class="muted">-</span>{/if}
    {:else if col.key === 'catalog'}
      {ago(t.catalog_synced_at)}
    {:else if col.key === 'version'}
      {t.app_version ?? '-'}
    {/if}
  {/snippet}
</DataTable>

<style>
  small {
    display: block;
    color: var(--color-text-muted);
    font-size: var(--text-xs);
  }
  small.err {
    color: var(--color-danger);
    max-width: 280px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .muted {
    color: var(--color-text-muted);
  }
</style>
