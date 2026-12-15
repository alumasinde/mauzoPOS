<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import type { Product } from '@mauzo/types';
  import { Badge, Button, DataTable, Icon, Modal, Select, TextField, toast, PageHeader } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import { purchasingApi, type Supplier } from '#lib/purchasing/api.ts';
  import {
    createCarcass,
    getCarcass,
    listCarcasses,
    type Carcass,
    type CarcassDetail,
  } from '#lib/butchery/api.ts';
  import CarcassDetailModal from '#lib/butchery/CarcassDetail.svelte';

  let rows = $state<Carcass[]>([]);
  let loading = $state(true);
  let status = $state('');
  let products = $state<Product[]>([]);
  let suppliers = $state<Supplier[]>([]);

  const canManage = $derived(auth.can('butchery.carcass.manage'));

  // Register form.
  let formOpen = $state(false);
  let form = $state({ product_id: '', supplier_id: '', ref_no: '', weight_kg: '', cost: '', note: '' });
  let saving = $state(false);

  // Detail + breakdown.
  let detail = $state<CarcassDetail | null>(null);

  const columns = [
    { key: 'carcass', label: 'Carcass' },
    { key: 'supplier', label: 'Supplier' },
    { key: 'weight', label: 'Weight', width: '110px', align: 'right' as const },
    { key: 'cost', label: 'Cost', width: '120px', align: 'right' as const },
    { key: 'yield', label: 'Used / yield', width: '140px', align: 'right' as const },
    { key: 'status', label: 'Status', width: '90px' },
    { key: 'actions', label: '', width: '140px', align: 'right' as const },
  ];

  function yieldPct(c: Carcass): string {
    const w = Number(c.weight_kg);
    const u = Number(c.used_kg ?? 0);
    if (!w) return '-';
    return `${((u / w) * 100).toFixed(1)}%`;
  }

  async function load() {
    loading = true;
    try {
      rows = await listCarcasses(status || undefined);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load carcasses');
    } finally {
      loading = false;
    }
  }

  function openForm() {
    form = { product_id: '', supplier_id: '', ref_no: '', weight_kg: '', cost: '', note: '' };
    formOpen = true;
  }

  async function save() {
    saving = true;
    try {
      await createCarcass({
        product_id: form.product_id,
        supplier_id: form.supplier_id || undefined,
        ref_no: form.ref_no,
        weight_kg: form.weight_kg,
        cost: form.cost,
        note: form.note,
      });
      toast.success('Carcass registered');
      formOpen = false;
      load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Save failed');
    } finally {
      saving = false;
    }
  }

  async function openDetail(c: Carcass) {
    try {
      detail = await getCarcass(c.public_id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load carcass');
    }
  }

  onMount(async () => {
    const [ps, ss] = await Promise.all([
      api.list<Product>('/api/v1/t/catalog/products', { per_page: 500 }).catch(() => null),
      purchasingApi.suppliers({}, 1).catch(() => null),
    ]);
    products = ps?.data ?? [];
    suppliers = ss?.data ?? [];
    await load();
  });
</script>

<PageHeader title="Butchery" icon="box" sub="Carcass register, cut breakdown and yield">
  {#snippet actions()}
    {#if canManage}<Button variant="primary" onclick={openForm}>
        <Icon name="plus" size={14} /> Register carcass
      </Button>{/if}
  {/snippet}
</PageHeader>

<div class="tabs">
  {#each ['', 'open', 'closed'] as t (t)}
    <button
      class:active={status === t}
      onclick={() => {
        status = t;
        load();
      }}
    >
      {t === '' ? 'All' : t}
    </button>
  {/each}
</div>

<DataTable {columns} {rows} rowKey={(c) => c.public_id} {loading} empty="No carcasses registered yet.">
  {#snippet cell(c: Carcass, col)}
    {#if col.key === 'carcass'}
      <strong>{c.product_name ?? c.product_id}</strong>
      <div class="dim">{c.product_sku}{c.ref_no ? ` · ${c.ref_no}` : ''}</div>
      <div class="dim">{formatDate(c.created_at)}</div>
    {:else if col.key === 'supplier'}
      {c.supplier_name ?? '-'}
    {:else if col.key === 'weight'}
      <span class="num">{Number(c.weight_kg).toFixed(3)} kg</span>
    {:else if col.key === 'cost'}
      <span class="num">{formatMoney(c.cost)}</span>
    {:else if col.key === 'yield'}
      <span class="num">{Number(c.used_kg ?? 0).toFixed(3)} kg · {yieldPct(c)}</span>
    {:else if col.key === 'status'}
      <Badge tone={c.status === 'open' ? 'info' : 'neutral'}>{c.status}</Badge>
    {:else if col.key === 'actions'}
      <span class="actions">
        <Button size="sm" variant="ghost" onclick={() => openDetail(c)}>Open</Button>
      </span>
    {/if}
  {/snippet}
</DataTable>

<Modal bind:open={formOpen} title="Register carcass" size="lg">
  <div class="grid">
    <label class="fld">
      <span>Carcass product *</span>
      <Select bind:value={form.product_id}>
        <option value="">Choose the bulk product (e.g. Beef side)</option>
        {#each products.filter((p) => p.track_stock && p.sell_by === 'weight') as p (p.id)}<option
            value={p.id}
          >
            {p.name} ({p.sku})
          </option>{/each}
      </Select>
    </label>
    <label class="fld">
      <span>Supplier</span>
      <Select bind:value={form.supplier_id}>
        <option value="">-</option>
        {#each suppliers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
      </Select>
    </label>
    <TextField label="Reference (ear tag / batch)" bind:value={form.ref_no} />
    <TextField label="Weight (kg) *" bind:value={form.weight_kg} placeholder="0.000" />
    <TextField label="Cost (KSh) *" bind:value={form.cost} placeholder="0.00" />
    <TextField label="Note" bind:value={form.note} />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (formOpen = false)}>Cancel</Button>
    <Button variant="primary" disabled={saving || !form.product_id} onclick={save}>Register</Button>
  {/snippet}
</Modal>

<CarcassDetailModal
  {detail}
  {products}
  {canManage}
  onclose={() => (detail = null)}
  onupdated={(d) => {
    detail = d;
    load();
  }}
/>

<style>
  .tabs {
    display: flex;
    gap: 0.4rem;
    margin-bottom: 1rem;
  }
  .tabs button {
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    color: var(--color-text);
    border-radius: 999px;
    padding: 0.3rem 0.9rem;
    font-size: 0.85rem;
    cursor: pointer;
    text-transform: capitalize;
  }
  .tabs button.active {
    background: var(--color-primary);
    color: #fff;
    border-color: var(--color-primary);
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .dim {
    color: var(--color-text-muted);
    font-size: 0.8rem;
  }
  .actions {
    display: inline-flex;
    gap: 0.4rem;
  }
</style>
