<script lang="ts">
  // Platform analytics: tenants, trading volume, and the health of every
  // till's offline sync and every business's KRA eTIMS queue.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { StatCard, toast } from '@mauzo/ui';
  import { formatMoney } from '@mauzo/utils';
  import { resolve } from '$app/paths';
  import { analyticsApi, type PlatformOverview } from './api.ts';

  let o = $state<PlatformOverview | null>(null);

  async function load() {
    try {
      o = await analyticsApi.overview();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load analytics');
    }
  }
  onMount(() => {
    void load();
    const t = setInterval(() => void load(), 60_000);
    return () => clearInterval(t);
  });

  const syncIssues = $derived(o ? o.sync.failed_sales + o.sync.open_dead_letters : 0);
  const etimsIssues = $derived(o ? o.etims.rejected + o.etims.review + o.etims.devices_error : 0);
</script>

{#if o}
  <div class="cards">
    <StatCard
      label="Tenants (active)"
      value={`${o.tenants_total} (${o.tenants_by_status.active ?? 0})`}
      icon="building"
      tone="blue"
    />
    <StatCard label="Trading (30 days)" value={String(o.active_tenants_30d)} icon="store" tone="teal" />
    <StatCard label="Sales (30 days)" value={formatMoney(o.sales_total_30d)} icon="receipt" tone="green" />
    <StatCard
      label="Tills online"
      value={`${o.terminals_online} of ${o.terminals_total}`}
      icon="monitor"
      tone={o.terminals_online < o.terminals_total ? 'orange' : 'green'}
    />
  </div>

  <div class="grid">
    <section class="card">
      <h2>Offline sync <a href={resolve('/sync')}>Tills needing attention →</a></h2>
      <dl>
        <dt>Sales waiting on tills</dt>
        <dd>{o.sync.pending_sales}</dd>
        <dt>Tills with a backlog</dt>
        <dd>{o.sync.tills_with_backlog}</dd>
        <dt>Failing uploads</dt>
        <dd class:bad={o.sync.failed_sales > 0}>{o.sync.failed_sales}</dd>
        <dt>Refused uploads (open)</dt>
        <dd class:bad={o.sync.open_dead_letters > 0}>{o.sync.open_dead_letters}</dd>
        <dt>Conflicts to review</dt>
        <dd>{o.sync.open_conflicts}</dd>
      </dl>
      {#if syncIssues === 0}<p class="ok">No failing or refused uploads.</p>{/if}
    </section>

    <section class="card">
      <h2>KRA eTIMS</h2>
      <dl>
        <dt>Live devices</dt>
        <dd>{o.etims.devices_live}</dd>
        <dt>Devices refused by KRA</dt>
        <dd class:bad={o.etims.devices_error > 0}>{o.etims.devices_error}</dd>
        <dt>Invoices waiting</dt>
        <dd>{o.etims.pending}</dd>
        <dt>Refused invoices</dt>
        <dd class:bad={o.etims.rejected > 0}>{o.etims.rejected}</dd>
        <dt>To check on KRA portal</dt>
        <dd class:bad={o.etims.review > 0}>{o.etims.review}</dd>
      </dl>
      {#if etimsIssues === 0}<p class="ok">No refused invoices or devices.</p>{/if}
    </section>

    <section class="card">
      <h2>Top tenants (30 days)</h2>
      <table>
        <tbody>
          {#each o.top_tenants.filter((t) => t.sales > 0) as t (t.slug)}
            <tr>
              <td>{t.tenant}</td><td class="num">{t.sales} sales</td><td class="num">
                {formatMoney(t.total)}
              </td>
            </tr>
          {:else}
            <tr><td class="muted">No sales in the last 30 days.</td></tr>
          {/each}
        </tbody>
      </table>
    </section>
  </div>
{/if}

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
    gap: var(--space-3);
    margin-top: var(--space-5);
  }
  .grid {
    display: grid;
    gap: var(--space-4);
    grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
    margin-top: var(--space-4);
  }
  .card {
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-lg);
    padding: var(--space-4);
  }
  .card h2 {
    margin: 0 0 var(--space-3);
    font-size: var(--text-lg);
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: var(--space-2);
  }
  .card h2 a {
    font-size: var(--text-sm);
    font-weight: 500;
    color: var(--color-primary);
  }
  dl {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 6px var(--space-3);
    margin: 0;
    font-size: var(--text-sm);
  }
  dt {
    color: var(--color-text-muted);
  }
  dd {
    margin: 0;
    font-weight: 600;
    text-align: right;
  }
  dd.bad {
    color: var(--color-danger);
  }
  .ok {
    margin: var(--space-3) 0 0;
    color: var(--color-success, #2e9d5b);
    font-size: var(--text-sm);
  }
  table {
    width: 100%;
    font-size: var(--text-sm);
    border-collapse: collapse;
  }
  td {
    padding: 4px 0;
    border-bottom: 1px solid var(--color-border);
  }
  .num {
    text-align: right;
    white-space: nowrap;
    padding-left: var(--space-2);
  }
  .muted {
    color: var(--color-text-muted);
  }
</style>
