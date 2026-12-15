<script lang="ts">
  // Purchase orders: draft -> approve -> receive lifecycle.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, Button, DataTable, Icon, PageHeader, Pager, Select, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import type { Branch, Product } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import { purchasingApi, type PurchaseOrder, type Supplier } from '#lib/purchasing/api.ts';
  import OrderDetail from '#lib/purchasing/OrderDetail.svelte';
  import OrderForm from '#lib/purchasing/OrderForm.svelte';

  let rows = $state<PurchaseOrder[]>([]);
  let suppliers = $state<Supplier[]>([]);
  let branches = $state<Branch[]>([]);
  let products = $state<Product[]>([]);
  let total = $state(0);
  let page = $state(1);
  let loading = $state(true);
  let status = $state('');
  let supplierId = $state('');
  let detail = $state<PurchaseOrder | null>(null);
  let editing = $state<PurchaseOrder | 'new' | null>(null);

  const canCreate = $derived(auth.can('purchasing.order.create'));

  const columns = [
    { key: 'order_no', label: 'PO #', width: '90px' },
    { key: 'supplier', label: 'Supplier' },
    { key: 'branch', label: 'Branch', width: '140px' },
    { key: 'expected', label: 'Expected', width: '120px' },
    { key: 'items', label: 'Lines', width: '70px', align: 'right' as const },
    { key: 'total', label: 'Total', width: '120px', align: 'right' as const },
    { key: 'status', label: 'Status', width: '150px' },
  ];

  async function load() {
    loading = true;
    try {
      const res = await purchasingApi.orders({ status, supplier_id: supplierId }, page);
      rows = res.data ?? [];
      total = res.meta.total;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load purchase orders');
    } finally {
      loading = false;
    }
  }

  async function openDetail(o: PurchaseOrder) {
    try {
      detail = await purchasingApi.order(o.id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load the order');
    }
  }

  function tone(s: string): 'neutral' | 'success' | 'warning' | 'info' | 'danger' {
    switch (s) {
      case 'draft':
        return 'neutral';
      case 'approved':
        return 'info';
      case 'partially_received':
        return 'warning';
      case 'received':
        return 'success';
      default:
        return 'danger';
    }
  }

  onMount(async () => {
    const [sup, br, pr] = await Promise.all([
      purchasingApi.suppliers({}, 1).catch(() => null),
      api.get<Branch[]>('/api/v1/t/branches/accessible').catch(() => [] as Branch[]),
      api.list<Product>('/api/v1/t/catalog/products', { per_page: 500 }).catch(() => null),
    ]);
    suppliers = sup?.data ?? [];
    branches = br;
    products = pr?.data ?? [];
  });

  $effect(() => {
    void branch.id;
    void status;
    void supplierId;
    void page;
    void load();
  });
</script>

<PageHeader title="Purchase orders" icon="file" sub="Replenishment requests to suppliers.">
  {#snippet actions()}
    {#if canCreate}
      <Button variant="primary" onclick={() => (editing = 'new')}>
        <Icon name="plus" size={16} /> New order
      </Button>
    {/if}
  {/snippet}
</PageHeader>

<div class="filters">
  <Select bind:value={status} onchange={() => (page = 1)}>
    <option value="">All statuses</option>
    <option value="draft">Draft</option>
    <option value="approved">Approved</option>
    <option value="partially_received">Partially received</option>
    <option value="received">Received</option>
    <option value="cancelled">Cancelled</option>
  </Select>
  <Select bind:value={supplierId} onchange={() => (page = 1)}>
    <option value="">All suppliers</option>
    {#each suppliers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
  </Select>
</div>

<DataTable
  {columns}
  {rows}
  rowKey={(o) => o.id}
  {loading}
  empty="No purchase orders."
  onrowclick={openDetail}
>
  {#snippet cell(o: PurchaseOrder, col)}
    {#if col.key === 'order_no'}<strong>#{o.order_no}</strong>
    {:else if col.key === 'expected'}{o.expected_date ? formatDate(o.expected_date) : '-'}
    {:else if col.key === 'items'}{o.line_count}
    {:else if col.key === 'total'}{formatMoney(o.total)}
    {:else if col.key === 'status'}
      <Badge tone={tone(o.status)}>{o.status.replaceAll('_', ' ')}</Badge>
    {:else}
      {(o as unknown as Record<string, string>)[col.key] ?? '-'}
    {/if}
  {/snippet}
</DataTable>

<Pager {page} {total} perPage={25} onpage={(p) => (page = p)} />

{#if detail && editing === null}
  <OrderDetail
    order={detail}
    onclose={() => (detail = null)}
    onchanged={async () => {
      if (detail) detail = await purchasingApi.order(detail.id).catch(() => detail);
      await load();
    }}
    onedit={(o) => {
      detail = null;
      editing = o;
    }}
  />
{/if}

<OrderForm
  order={editing}
  {suppliers}
  {branches}
  {products}
  onclose={() => (editing = null)}
  onsaved={load}
/>
