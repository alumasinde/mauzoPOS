<script lang="ts">
  // Statutory VAT rates per KRA tax type. A change is recorded ahead with
  // the date the law takes effect; on that day every tenant's products and
  // tills move to it. Past sales keep the rate they were charged.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, Button, Modal, TextField, toast } from '@mauzo/ui';
  import { dayISO } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';

  interface RateRow {
    id: number;
    code: string;
    rate: string;
    effective_from: string;
    note: string;
    created_at: string;
  }
  interface TaxType {
    code: string;
    label: string;
    charges_vat: boolean;
    current_rate: string;
    history: RateRow[];
  }

  let types = $state<TaxType[]>([]);
  let loading = $state(true);
  let open = $state(false);
  let saving = $state(false);
  let form = $state({ code: 'B', rate: '', effective_from: '', note: '' });
  let errors = $state<Record<string, string>>({});

  const canManage = $derived(auth.can('platform.tax.manage'));
  const today = dayISO();

  async function load() {
    loading = true;
    try {
      types = (await api.get<TaxType[]>('/api/v1/platform/tax/types')) ?? [];
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load tax rates');
    } finally {
      loading = false;
    }
  }

  function openAdd(code = 'B') {
    form = { code, rate: '', effective_from: today, note: '' };
    errors = {};
    open = true;
  }

  async function save() {
    saving = true;
    errors = {};
    try {
      await api.post('/api/v1/platform/tax/rates', form);
      toast.success('Rate change recorded.');
      open = false;
      await load();
    } catch (e) {
      if (e instanceof ApiError && e.details) errors = e.details as Record<string, string>;
      toast.error(e instanceof ApiError ? e.message : 'Save failed');
    } finally {
      saving = false;
    }
  }

  async function remove(r: RateRow) {
    if (
      !confirm(
        `Cancel the scheduled ${r.code} rate of ${Number(r.rate)}% from ${r.effective_from.slice(0, 10)}?`,
      )
    )
      return;
    try {
      await api.del(`/api/v1/platform/tax/rates/${r.id}`);
      toast.success('Scheduled change cancelled.');
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not cancel');
    }
  }

  onMount(load);
</script>

<header class="head">
  <div>
    <h1>Tax rates</h1>
    <p class="sub">
      KRA tax types A-E. Record a change before it takes effect; it applies to every tenant on that date.
    </p>
  </div>
  {#if canManage}<Button onclick={() => openAdd()}>Record rate change</Button>{/if}
</header>

{#if loading}
  <p class="dim">Loading…</p>
{:else}
  {#each types as t (t.code)}
    <section class="type">
      <h2>
        <span class="code">{t.code}</span>
        {t.label}
        {#if t.charges_vat}<Badge tone="info">{Number(t.current_rate)}% today</Badge>{:else}<Badge>
            no VAT
          </Badge>{/if}
      </h2>
      <table>
        <thead><tr><th>Effective from</th><th>Rate</th><th>Note</th><th></th></tr></thead>
        <tbody>
          {#each t.history as h (h.id)}
            <tr>
              <td>{h.effective_from.slice(0, 10)}</td>
              <td>{Number(h.rate)}%</td>
              <td>{h.note}</td>
              <td class="act">
                {#if canManage && h.effective_from.slice(0, 10) > today}
                  <Button size="sm" variant="ghost" onclick={() => remove(h)}>Cancel</Button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </section>
  {/each}
{/if}

<Modal bind:open title="Record a VAT rate change" locked={saving}>
  <div class="grid">
    <label class="field">
      <span>Tax type</span>
      <select bind:value={form.code}>
        {#each types.filter((t) => t.charges_vat) as t (t.code)}<option value={t.code}>
            {t.code} - {t.label}
          </option>{/each}
      </select>
    </label>
    <TextField label="New rate %" bind:value={form.rate} placeholder="16" error={errors.rate} />
    <TextField
      label="Effective from"
      type="date"
      min={today}
      bind:value={form.effective_from}
      error={errors.effective_from}
    />
    <TextField label="Note (e.g. Finance Act 2027)" bind:value={form.note} />
  </div>
  <p class="dim">Exempt, zero-rated and non-VAT types carry no VAT and cannot be given a rate.</p>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (open = false)} disabled={saving}>Cancel</Button>
    <Button onclick={save} loading={saving}>Save</Button>
  {/snippet}
</Modal>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 1rem;
    margin-bottom: 1.5rem;
  }
  h1 {
    margin: 0;
  }
  .sub,
  .dim {
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
  .type {
    margin-bottom: 1.25rem;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    padding: 0.75rem 1rem;
    background: var(--color-surface);
  }
  .type h2 {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    font-size: 1rem;
    margin: 0 0 0.5rem;
  }
  .code {
    font-weight: 800;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--text-sm);
  }
  th,
  td {
    text-align: left;
    padding: 4px 8px;
    border-bottom: 1px solid var(--color-border);
  }
  .act {
    text-align: right;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--text-sm);
  }
  select {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: 6px;
    font: inherit;
  }
</style>
