<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import type { Customer } from '@mauzo/types';
  import { Badge, Button, DataTable, Icon, Modal, TextField, toast, PageHeader } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import { adjust, balance, listTxns, type LoyaltyBalance, type LoyaltyTxn } from '#lib/loyalty/api.ts';

  let txns = $state<LoyaltyTxn[]>([]);
  let customers = $state<Customer[]>([]);
  let loading = $state(true);
  let search = $state('');

  const canManage = $derived(auth.can('loyalty.txn.manage'));

  // Customer lookup + balance panel.
  let sel = $state<LoyaltyBalance | null>(null);
  let adj = $state({ points: '', note: '' });
  let adjOpen = $state(false);
  let saving = $state(false);

  const matches = $derived(
    search.trim()
      ? customers.filter((c) =>
          `${c.name} ${c.phone} ${c.code}`.toLowerCase().includes(search.trim().toLowerCase()),
        )
      : customers,
  );

  const columns = [
    { key: 'at', label: 'When', width: '150px' },
    { key: 'customer', label: 'Customer' },
    { key: 'kind', label: 'Kind', width: '90px' },
    { key: 'points', label: 'Points', width: '110px', align: 'right' as const },
    { key: 'sale', label: 'Sale', width: '120px' },
    { key: 'note', label: 'Note' },
  ];

  function kindTone(k: string): 'success' | 'danger' | 'info' | 'neutral' {
    return k === 'earn' ? 'success' : k === 'redeem' ? 'danger' : 'info';
  }

  async function load() {
    loading = true;
    try {
      const [ts, cs] = await Promise.all([
        listTxns(),
        api.get<Customer[]>('/api/v1/t/customers?all=1').catch(() => [] as Customer[]),
      ]);
      txns = ts;
      customers = cs;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load loyalty data');
    } finally {
      loading = false;
    }
  }

  async function pick(c: Customer) {
    try {
      sel = await balance(c.id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load balance');
    }
  }

  async function saveAdjust() {
    if (!sel) return;
    saving = true;
    try {
      await adjust(sel.customer.id, adj.points, adj.note);
      toast.success('Points adjusted');
      adjOpen = false;
      sel = await balance(sel.customer.id);
      load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Adjust failed');
    } finally {
      saving = false;
    }
  }

  onMount(load);
</script>

<PageHeader title="Loyalty" icon="star" sub="Points balances, earning and redemption" />

<div class="layout">
  <aside class="pick">
    <TextField label="Find customer" bind:value={search} placeholder="name, phone or code" />
    <div class="list">
      {#each matches.slice(0, 30) as c (c.id)}
        <button class:active={sel?.customer.id === c.id} onclick={() => pick(c)}>
          <strong>{c.name}</strong><span class="dim">{c.phone || c.code || '-'}</span>
        </button>
      {:else}
        <p class="dim">No customers match.</p>
      {/each}
    </div>
  </aside>

  <section class="main">
    {#if sel}
      <div class="balance">
        <div><span class="dim">Customer</span><strong>{sel.customer.name}</strong></div>
        <div><span class="dim">Points</span><strong class="pts">{sel.points}</strong></div>
        <div>
          <span class="dim">Worth</span><strong>
            {formatMoney(String(Number(sel.points) * Number(sel.point_value)))}
          </strong>
        </div>
        <div><span class="dim">Earn</span><strong>{sel.points_per_100} pts / KSh 100</strong></div>
        <div><span class="dim">Point value</span><strong>KSh {sel.point_value}</strong></div>
        {#if canManage}
          <Button
            size="sm"
            onclick={() => {
              adj = { points: '', note: '' };
              adjOpen = true;
            }}
          >
            <Icon name="plus" size={14} /> Adjust
          </Button>
        {/if}
      </div>
      {#if sel.recent.length}
        <table class="lines">
          <thead><tr><th>When</th><th>Kind</th><th class="r">Points</th><th>Note</th></tr></thead>
          <tbody>
            {#each sel.recent as t (t.id)}
              <tr>
                <td class="dim">{formatDate(t.created_at)}</td>
                <td><Badge tone={kindTone(t.kind)}>{t.kind}</Badge></td>
                <td class="r num">{t.points}</td>
                <td>{t.note || '-'}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    {:else}
      <p class="dim pad">Pick a customer to see their points balance.</p>
    {/if}

    <h4>Recent activity</h4>
    <DataTable
      {columns}
      rows={txns}
      rowKey={(t) => String(t.id)}
      {loading}
      empty="No points movements yet - they appear once a customer earns or redeems."
    >
      {#snippet cell(t: LoyaltyTxn, col)}
        {#if col.key === 'at'}<span class="dim">{formatDate(t.created_at)}</span>
        {:else if col.key === 'customer'}<strong>{t.customer_name ?? t.customer_id}</strong>
        {:else if col.key === 'kind'}<Badge tone={kindTone(t.kind)}>{t.kind}</Badge>
        {:else if col.key === 'points'}<span class="num">{t.points}</span>
        {:else if col.key === 'sale'}{t.sale_id || '-'}
        {:else if col.key === 'note'}{t.note || '-'}
        {/if}
      {/snippet}
    </DataTable>
  </section>
</div>

<Modal bind:open={adjOpen} title="Adjust points - {sel?.customer.name ?? ''}">
  <div class="grid">
    <TextField label="Points (negative to deduct) *" bind:value={adj.points} placeholder="e.g. 50 or -20" />
    <TextField label="Note *" bind:value={adj.note} placeholder="reason" />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (adjOpen = false)}>Cancel</Button>
    <Button
      variant="primary"
      disabled={saving || !Number(adj.points) || !adj.note.trim()}
      onclick={saveAdjust}
    >
      Save
    </Button>
  {/snippet}
</Modal>

<style>
  .layout {
    display: grid;
    grid-template-columns: 280px 1fr;
    gap: 1.2rem;
    align-items: start;
  }
  .pick .list {
    margin-top: 0.6rem;
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 60vh;
    overflow: auto;
  }
  .pick button {
    text-align: left;
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    background: var(--color-surface);
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .pick button.active {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 12%, transparent);
  }
  .balance {
    display: flex;
    align-items: center;
    gap: 2rem;
    flex-wrap: wrap;
    padding: 0.9rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: 10px;
    background: var(--color-surface);
    margin-bottom: 1rem;
  }
  .balance > div {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .pts {
    font-size: 1.4rem;
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .dim {
    color: var(--color-text-muted);
    font-size: 0.8rem;
  }
  .pad {
    padding: 1rem;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }
  h4 {
    margin: 1.2rem 0 0.5rem;
    font-size: 0.85rem;
    color: var(--color-text);
  }
  table.lines {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
    margin-bottom: 1rem;
  }
  table.lines th,
  table.lines td {
    padding: 0.35rem 0.4rem;
    border-bottom: 1px solid var(--color-border);
    text-align: left;
  }
  table.lines th.r,
  table.lines td.r {
    text-align: right;
  }
</style>
