<script lang="ts">
  // Setup: what is still missing (readiness) and each branch's device.
  // Order of work: save details → initialise with KRA → download codes →
  // switch submission on.
  import { Badge, Button, toast } from '@mauzo/ui';
  import { formatDate } from '@mauzo/utils';
  import { ApiError } from '@mauzo/api-client';
  import { resolve } from '$app/paths';
  import { auth } from '#lib/auth.svelte.ts';
  import { etimsApi, type EtimsDevice, type Readiness } from './api.ts';
  import DeviceModal from './DeviceModal.svelte';

  interface Props {
    devices: EtimsDevice[];
    readiness: Readiness | null;
    loading: boolean;
    onchanged: () => void;
  }
  let { devices, readiness, loading, onchanged }: Props = $props();

  let editing = $state<EtimsDevice | null>(null);
  let modalOpen = $state(false);
  let busy = $state('');

  const canManage = $derived(auth.can('etims.device.manage'));

  async function act(d: EtimsDevice, what: string, fn: () => Promise<string>) {
    busy = d.branch_id + what;
    try {
      toast.success(await fn());
      onchanged();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'KRA request failed');
    } finally {
      busy = '';
    }
  }

  function initialize(d: EtimsDevice) {
    void act(d, 'init', async () => {
      await etimsApi.initialize(d.branch_id);
      return 'Device initialised with KRA.';
    });
  }
  function syncCodes(d: EtimsDevice) {
    void act(d, 'codes', async () => {
      const r = await etimsApi.syncCodes(d.branch_id);
      return `${r.codes} KRA codes and ${r.item_classes} item classifications downloaded.`;
    });
  }
  function toggle(d: EtimsDevice) {
    const msg = `Stop sending ${d.branch_name}'s invoices to KRA? Sales keep queuing and go out when you switch it back on.`;
    if (d.enabled && !confirm(msg)) return;
    void act(d, 'enable', async () => {
      await etimsApi.enable(d.branch_id, !d.enabled);
      return d.enabled ? 'Submission paused.' : 'Invoices now go to KRA.';
    });
  }

  function statusTone(d: EtimsDevice) {
    if (!d.configured) return 'neutral' as const;
    if (d.status === 'error') return 'danger' as const;
    if (d.status === 'active') return d.enabled ? ('success' as const) : ('info' as const);
    return 'warning' as const;
  }
  function statusText(d: EtimsDevice) {
    if (!d.configured) return 'Not set up';
    if (d.status === 'error') return 'KRA refused the device';
    if (d.status === 'active') return d.enabled ? 'Live' : 'Initialised (off)';
    return 'Saved — not initialised';
  }
</script>

{#if readiness}
  <section class="ready" class:ok={readiness.ready}>
    <h3>{readiness.ready ? 'Ready: every sale is fiscalised.' : 'Before going live'}</h3>
    <ul>
      {#each readiness.checks as c (c.key)}
        <li class:done={c.ok}>
          <span class="mark">{c.ok ? '✓' : '•'}</span>
          <div>
            {c.label}
            {#if !c.ok && c.count}<strong> — {c.count} to fix</strong>{/if}
            {#if c.detail && !c.ok}<small>{c.detail}</small>{/if}
            {#if !c.ok && c.sample?.length}
              <small>
                e.g. {c.sample.map((p) => p.name).join(', ')}{(c.count ?? 0) > c.sample.length ? '…' : ''} — edit
                them under <a href={resolve('/catalog')}>Products</a> (or import a CSV with the tax_code / etims_item_class
                columns).
              </small>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<div class="devices">
  {#if loading && !devices.length}<p class="dim">Loading…</p>{/if}
  {#each devices as d (d.branch_id)}
    <article class="device">
      <header>
        <h3>{d.branch_name}</h3>
        <Badge tone={statusTone(d)}>{statusText(d)}</Badge>
        {#if d.environment === 'sandbox' && d.configured}<Badge tone="warning">Sandbox</Badge>{/if}
      </header>
      {#if d.configured}
        <dl>
          <dt>KRA PIN</dt>
          <dd>{d.tin}</dd>
          <dt>KRA branch</dt>
          <dd>{d.bhf_id}{d.kra_branch_name ? ` · ${d.kra_branch_name}` : ''}</dd>
          <dt>Serial</dt>
          <dd>{d.device_serial}</dd>
          {#if d.cu_id}<dt>CU ID</dt>
            <dd>{d.cu_id}</dd>{/if}
          {#if d.taxpayer_name}<dt>Taxpayer</dt>
            <dd>{d.taxpayer_name}</dd>{/if}
          <dt>Last invoice no.</dt>
          <dd>{d.last_invoice_no || '—'}</dd>
          <dt>Codes</dt>
          <dd>{d.codes_synced_at ? formatDate(d.codes_synced_at) : 'not downloaded'}</dd>
          <dt>Last KRA OK</dt>
          <dd>{d.last_ok_at ? formatDate(d.last_ok_at) : '—'}</dd>
        </dl>
        {#if d.last_error}<p class="err">{d.last_error}</p>{/if}
      {:else}
        <p class="dim">No eTIMS device yet. Sales from this branch are not sent to KRA.</p>
      {/if}
      {#if canManage}
        <footer>
          <Button
            size="sm"
            variant="secondary"
            onclick={() => {
              editing = d;
              modalOpen = true;
            }}
          >
            {d.configured ? 'Edit details' : 'Set up'}
          </Button>
          {#if d.configured}
            <Button
              size="sm"
              variant="secondary"
              loading={busy === d.branch_id + 'init'}
              onclick={() => initialize(d)}
            >
              {d.has_key ? 'Re-initialise' : 'Initialise with KRA'}
            </Button>
          {/if}
          {#if d.has_key}
            <Button
              size="sm"
              variant="secondary"
              loading={busy === d.branch_id + 'codes'}
              onclick={() => syncCodes(d)}
            >
              Download KRA codes
            </Button>
            <Button
              size="sm"
              variant={d.enabled ? 'danger' : 'success'}
              loading={busy === d.branch_id + 'enable'}
              onclick={() => toggle(d)}
            >
              {d.enabled ? 'Pause submission' : 'Go live'}
            </Button>
          {/if}
        </footer>
      {/if}
    </article>
  {/each}
</div>

<DeviceModal bind:open={modalOpen} device={editing} onsaved={() => onchanged()} />

<style>
  .ready {
    border: 1px solid var(--color-border);
    border-left: 4px solid var(--color-warning, #e6a23c);
    border-radius: 8px;
    padding: var(--space-3);
    margin-bottom: var(--space-4);
    background: var(--color-surface);
  }
  .ready.ok {
    border-left-color: var(--color-success, #2e9d5b);
  }
  .ready h3 {
    margin: 0 0 var(--space-2);
    font-size: var(--text-md, 1rem);
  }
  .ready ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 6px;
  }
  .ready li {
    display: flex;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }
  .ready li.done {
    color: var(--color-text-muted);
  }
  .ready small {
    display: block;
    color: var(--color-text-muted);
  }
  .mark {
    width: 1rem;
    font-weight: 700;
  }
  li.done .mark {
    color: var(--color-success, #2e9d5b);
  }
  .devices {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    gap: var(--space-3);
  }
  .device {
    border: 1px solid var(--color-border);
    border-radius: 8px;
    padding: var(--space-3);
    background: var(--color-surface);
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .device header {
    display: flex;
    gap: var(--space-2);
    align-items: center;
    flex-wrap: wrap;
  }
  .device h3 {
    margin: 0;
    font-size: var(--text-md, 1rem);
    flex: 1;
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 2px var(--space-3);
    margin: 0;
    font-size: var(--text-sm);
  }
  dt {
    color: var(--color-text-muted);
  }
  dd {
    margin: 0;
    word-break: break-all;
  }
  footer {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-top: auto;
  }
  .err {
    color: var(--color-danger, #c0392b);
    font-size: var(--text-sm);
    margin: 0;
  }
  .dim {
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
</style>
