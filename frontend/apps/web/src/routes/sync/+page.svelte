<script lang="ts">
  // Offline sync - what every till holds that has not reached the server,
  // offline sales flagged for review, and uploads the server refused.
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import { ApiError } from '@mauzo/api-client';
  import { PageHeader, StatCard, toast } from '@mauzo/ui';
  import { branch } from '#lib/branch.svelte.ts';
  import { syncApi, type SyncOverview } from '#lib/sync/api.ts';
  import TerminalsPanel from '#lib/sync/TerminalsPanel.svelte';
  import ConflictsPanel from '#lib/sync/ConflictsPanel.svelte';
  import DeadLettersPanel from '#lib/sync/DeadLettersPanel.svelte';

  type Tab = 'terminals' | 'conflicts' | 'refused';
  const TABS: Tab[] = ['terminals', 'conflicts', 'refused'];

  let overview = $state<SyncOverview | null>(null);
  let loading = $state(true);
  let tab = $state<Tab>(urlTab());

  function urlTab(): Tab {
    const t = page.url.searchParams.get('tab') as Tab | null;
    return t && TABS.includes(t) ? t : 'terminals';
  }

  function switchTab(t: Tab) {
    tab = t;
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- query-only change on this page
    goto(t === 'terminals' ? '?' : `?tab=${t}`, { replace: true, reset: false });
  }

  async function load() {
    try {
      overview = await syncApi.overview();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load sync status');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void branch.id; // reload when the top-bar branch changes
    void load();
    const t = setInterval(() => void load(), 30_000);
    return () => clearInterval(t);
  });

  const labels: Record<Tab, string> = $derived({
    terminals: 'Terminals',
    conflicts: `To review${overview?.open_conflicts ? ` (${overview.open_conflicts})` : ''}`,
    refused: `Refused uploads${overview?.open_dead_letters ? ` (${overview.open_dead_letters})` : ''}`,
  });
</script>

<PageHeader
  title="Offline sync"
  icon="refresh"
  sub="Tills keep selling without internet. Their sales upload on their own; anything that needs a person shows up here."
/>

<div class="cards">
  <StatCard
    label="Tills online"
    value={overview ? `${overview.online} of ${overview.terminals}` : '-'}
    icon="monitor"
    tone={overview && overview.online < overview.terminals ? 'orange' : 'green'}
  />
  <StatCard
    label="Sales waiting on tills"
    value={String(overview?.pending_sales ?? 0)}
    icon="upload"
    tone={(overview?.pending_sales ?? 0) > 0 ? 'orange' : 'green'}
  />
  <StatCard
    label="Conflicts to review"
    value={String(overview?.open_conflicts ?? 0)}
    icon="alert"
    tone={(overview?.open_conflicts ?? 0) > 0 ? 'orange' : 'green'}
  />
  <StatCard
    label="Refused uploads"
    value={String(overview?.open_dead_letters ?? 0)}
    icon="inbox"
    tone={(overview?.open_dead_letters ?? 0) > 0 ? 'red' : 'green'}
  />
</div>

<nav class="tabs">
  {#each TABS as t (t)}
    <button class:active={tab === t} onclick={() => switchTab(t)}>{labels[t]}</button>
  {/each}
</nav>

{#if tab === 'terminals'}
  <TerminalsPanel rows={overview?.items ?? []} {loading} />
{:else if tab === 'conflicts'}
  <ConflictsPanel onchanged={load} />
{:else}
  <DeadLettersPanel onchanged={load} />
{/if}

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .tabs {
    display: flex;
    gap: 4px;
    margin-bottom: var(--space-3);
    border-bottom: 1px solid var(--color-border);
  }
  .tabs button {
    border: none;
    background: none;
    padding: var(--space-2) var(--space-3);
    cursor: pointer;
    color: var(--color-text-muted);
    font: inherit;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }
  .tabs button.active {
    color: var(--color-text);
    font-weight: 600;
    border-bottom-color: var(--color-primary);
  }
</style>
