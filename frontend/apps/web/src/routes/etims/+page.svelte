<script lang="ts">
  // KRA eTIMS — set up each branch's OSCU device and watch every fiscal
  // invoice. Sales are signed at checkout; anything KRA could not take right
  // away is resent in order by the background worker.
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import { ApiError } from '@mauzo/api-client';
  import { Button, PageHeader, StatCard, toast } from '@mauzo/ui';
  import { auth } from '#lib/auth.svelte.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import { etimsApi, type EtimsCounts, type EtimsDevice, type Readiness } from '#lib/etims/api.ts';
  import DevicesPanel from '#lib/etims/DevicesPanel.svelte';
  import InvoicesPanel from '#lib/etims/InvoicesPanel.svelte';

  type Tab = 'setup' | 'invoices';
  let tab = $state<Tab>(page.url.searchParams.get('tab') === 'invoices' ? 'invoices' : 'setup');
  let devices = $state<EtimsDevice[]>([]);
  let readiness = $state<Readiness | null>(null);
  let counts = $state<EtimsCounts | null>(null);
  let loading = $state(true);
  let sending = $state(false);
  let invStatus = $state('all');
  let reloadKey = $state(0);

  const canRetry = $derived(auth.can('etims.invoice.retry'));

  function switchTab(t: Tab, status?: string) {
    tab = t;
    if (status) invStatus = status;
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- query-only change on this page
    goto(t === 'setup' ? '?' : '?tab=invoices', { replace: true, reset: false });
  }

  async function load() {
    try {
      const [d, r, c] = await Promise.all([etimsApi.devices(), etimsApi.readiness(), etimsApi.summary()]);
      devices = d ?? [];
      readiness = r;
      counts = c;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load eTIMS status');
    } finally {
      loading = false;
    }
  }

  async function sendNow() {
    sending = true;
    try {
      counts = await etimsApi.sendNow();
      toast.success(
        counts.pending
          ? `${counts.pending} still waiting — KRA may be slow; the worker keeps trying.`
          : 'All invoices sent.',
      );
      reloadKey++;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Send failed');
    } finally {
      sending = false;
    }
  }

  $effect(() => {
    void branch.id;
    void load();
    const t = setInterval(() => void load(), 30_000);
    return () => clearInterval(t);
  });

  const live = $derived(devices.filter((d) => d.enabled && d.status === 'active').length);
</script>

<PageHeader
  title="KRA eTIMS"
  icon="shield"
  sub="Every sale, refund and void is sent to KRA and signed. The receipt carries KRA's QR code and signature."
>
  {#snippet actions()}
    {#if canRetry && counts && counts.pending > 0}
      <Button variant="secondary" loading={sending} onclick={sendNow}>Send waiting invoices now</Button>
    {/if}
  {/snippet}
</PageHeader>

<div class="cards">
  <StatCard
    label="Live branches"
    value={`${live} of ${devices.length}`}
    icon="building"
    tone={live ? 'green' : 'orange'}
  />
  <StatCard label="Signed by KRA" value={String(counts?.signed ?? 0)} icon="shield" tone="green" />
  <button class="card-btn" onclick={() => switchTab('invoices', 'pending')}>
    <StatCard
      label="Waiting to send"
      value={String(counts?.pending ?? 0)}
      icon="upload"
      tone={(counts?.pending ?? 0) > 0 ? 'orange' : 'green'}
    />
  </button>
  <button class="card-btn" onclick={() => switchTab('invoices', 'rejected')}>
    <StatCard
      label="Refused / to check"
      value={String((counts?.rejected ?? 0) + (counts?.review ?? 0))}
      icon="alert"
      tone={(counts?.rejected ?? 0) + (counts?.review ?? 0) > 0 ? 'red' : 'green'}
    />
  </button>
</div>

<nav class="tabs">
  <button class:active={tab === 'setup'} onclick={() => switchTab('setup')}>Setup</button>
  <button class:active={tab === 'invoices'} onclick={() => switchTab('invoices')}>Invoices</button>
</nav>

{#if tab === 'setup'}
  <DevicesPanel {devices} {readiness} {loading} onchanged={load} />
{:else}
  {#key reloadKey}
    <InvoicesPanel bind:status={invStatus} onchanged={load} />
  {/key}
{/if}

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .card-btn {
    all: unset;
    cursor: pointer;
    display: block;
  }
  .card-btn:focus-visible {
    outline: 2px solid var(--color-primary);
    border-radius: 8px;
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
