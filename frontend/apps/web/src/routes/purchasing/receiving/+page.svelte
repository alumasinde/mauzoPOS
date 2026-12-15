<script lang="ts">
  // Goods receiving desk: open orders awaiting delivery, posted GRNs and
  // stock sent back to suppliers.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import {
    Badge,
    Button,
    DataTable,
    Icon,
    Modal,
    PageHeader,
    Pager,
    Select,
    TextField,
    toast,
  } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import type { Branch, Product } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import {
    purchasingApi,
    type GRN,
    type PurchaseOrder,
    type Supplier,
    type SupplierReturn,
  } from '#lib/purchasing/api.ts';
  import ReceiveModal from '#lib/purchasing/ReceiveModal.svelte';

  type Tab = 'open' | 'grns' | 'returns';
  let tab = $state<Tab>('open');

  let openOrders = $state<PurchaseOrder[]>([]);
  let grns = $state<GRN[]>([]);
  let returns = $state<SupplierReturn[]>([]);
  let suppliers = $state<Supplier[]>([]);
  let branches = $state<Branch[]>([]);
  let products = $state<Product[]>([]);
  let total = $state(0);
  let page = $state(1);
  let loading = $state(true);
  let busy = $state(false);

  let receiving = $state<PurchaseOrder | null>(null);
  let grnDetail = $state<GRN | null>(null);
  let returnDetail = $state<SupplierReturn | null>(null);
  let returnOpen = $state(false);
  let retForm = $state({ supplier_id: '', branch_id: '', reason: '' });
  let retLines = $state<{ product_id: string; qty: string; unit_cost: string }[]>([]);

  const canReceive = $derived(auth.can('purchasing.grn.create'));

  const openCols = [
    { key: 'order_no', label: 'PO #', width: '90px' },
    { key: 'supplier', label: 'Supplier' },
    { key: 'branch', label: 'Branch', width: '140px' },
    { key: 'expected', label: 'Expected', width: '120px' },
    { key: 'progress', label: 'Received', width: '160px' },
    { key: 'total', label: 'Total', width: '120px', align: 'right' as const },
    { key: 'act', label: '', width: '110px', align: 'right' as const },
  ];
  const grnCols = [
    { key: 'grn_no', label: 'GRN #', width: '90px' },
    { key: 'order_no', label: 'PO #', width: '90px' },
    { key: 'supplier', label: 'Supplier' },
    { key: 'branch', label: 'Branch', width: '140px' },
    { key: 'received_at', label: 'Received', width: '130px' },
    { key: 'by', label: 'By', width: '140px' },
  ];
  const retCols = [
    { key: 'return_no', label: 'Return #', width: '100px' },
    { key: 'supplier', label: 'Supplier' },
    { key: 'branch', label: 'Branch', width: '140px' },
    { key: 'reason', label: 'Reason' },
    { key: 'created_at', label: 'Posted', width: '120px' },
    { key: 'total', label: 'Credit', width: '120px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      if (tab === 'open') {
        const res = await purchasingApi.orders({ receivable: true }, page);
        openOrders = res.data ?? [];
        total = res.meta.total;
      } else if (tab === 'grns') {
        const res = await purchasingApi.grns({}, page);
        grns = res.data ?? [];
        total = res.meta.total;
      } else {
        const res = await purchasingApi.returns({}, page);
        returns = res.data ?? [];
        total = res.meta.total;
      }
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load');
    } finally {
      loading = false;
    }
  }

  async function openReceive(o: PurchaseOrder) {
    try {
      receiving = await purchasingApi.order(o.id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load the order');
    }
  }

  async function openGRN(g: GRN) {
    try {
      grnDetail = await purchasingApi.grn(g.id);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load the GRN');
    }
  }

  function openReturnForm() {
    retForm = { supplier_id: '', branch_id: branches[0]?.id ?? '', reason: '' };
    retLines = [{ product_id: '', qty: '', unit_cost: '' }];
    returnOpen = true;
  }

  async function postReturn() {
    busy = true;
    try {
      await purchasingApi.createReturn({
        supplier_id: retForm.supplier_id,
        branch_id: retForm.branch_id,
        reason: retForm.reason,
        items: retLines
          .filter((l) => l.product_id && Number(l.qty) > 0)
          .map((l) => ({
            product_id: l.product_id,
            qty: String(l.qty),
            unit_cost: l.unit_cost !== '' && l.unit_cost != null ? String(l.unit_cost) : undefined,
          })),
      });
      toast.success('Supplier return posted');
      returnOpen = false;
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not post the return');
    } finally {
      busy = false;
    }
  }

  const retValid = $derived(
    retForm.supplier_id !== '' &&
      retForm.branch_id !== '' &&
      retLines.some((l) => l.product_id && Number(l.qty) > 0),
  );

  function progress(o: PurchaseOrder): { got: number; want: number } {
    return { got: Number(o.received_qty), want: Number(o.ordered_qty) };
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
    void tab;
    void page;
    void load();
  });
</script>

<PageHeader
  title="Goods receiving"
  icon="inbox"
  sub="Receive deliveries against purchase orders, and return stock to suppliers."
>
  {#snippet actions()}
    {#if canReceive}
      <Button variant="primary" onclick={openReturnForm}>
        <Icon name="undo" size={16} /> Return to supplier
      </Button>
    {/if}
  {/snippet}
</PageHeader>

<div class="tabs">
  {#each [['open', 'To receive'], ['grns', 'Received (GRNs)'], ['returns', 'Supplier returns']] as [t, label] (t)}
    <button
      class:active={tab === t}
      onclick={() => {
        tab = t as Tab;
        page = 1;
      }}
    >
      {label}
    </button>
  {/each}
</div>

{#if tab === 'open'}
  <DataTable
    columns={openCols}
    rows={openOrders}
    rowKey={(o) => o.id}
    {loading}
    empty="Nothing awaiting delivery."
  >
    {#snippet cell(o: PurchaseOrder, col)}
      {#if col.key === 'order_no'}<strong>#{o.order_no}</strong>
      {:else if col.key === 'expected'}
        {@const late = o.expected_date !== null && new Date(o.expected_date) < new Date()}
        {#if o.expected_date}<Badge tone={late ? 'danger' : 'neutral'}>
            {formatDate(o.expected_date)}
          </Badge>{:else}-{/if}
      {:else if col.key === 'progress'}
        {@const p = progress(o)}
        <Badge tone={p.got === 0 ? 'neutral' : 'warning'}>{p.got}/{p.want} units</Badge>
      {:else if col.key === 'total'}{formatMoney(o.total)}
      {:else if col.key === 'act'}
        {#if canReceive}
          <Button
            size="sm"
            variant="primary"
            onclick={(e) => {
              e.stopPropagation();
              void openReceive(o);
            }}
          >
            Receive
          </Button>
        {/if}
      {:else}
        {(o as unknown as Record<string, string>)[col.key] ?? '-'}
      {/if}
    {/snippet}
  </DataTable>
{:else if tab === 'grns'}
  <DataTable
    columns={grnCols}
    rows={grns}
    rowKey={(g) => g.id}
    {loading}
    empty="No GRNs posted yet."
    onrowclick={openGRN}
  >
    {#snippet cell(g: GRN, col)}
      {#if col.key === 'grn_no'}<strong>#{g.grn_no}</strong>
      {:else if col.key === 'order_no'}#{g.order_no}
      {:else if col.key === 'received_at'}{formatDate(g.received_at)}
      {:else if col.key === 'by'}{g.created_by_name || '-'}
      {:else}
        {(g as unknown as Record<string, string>)[col.key] ?? '-'}
      {/if}
    {/snippet}
  </DataTable>
{:else}
  <DataTable
    columns={retCols}
    rows={returns}
    rowKey={(r) => r.id}
    {loading}
    empty="No supplier returns."
    onrowclick={(r) => (returnDetail = r)}
  >
    {#snippet cell(r: SupplierReturn, col)}
      {#if col.key === 'return_no'}<strong>#{r.return_no}</strong>
      {:else if col.key === 'created_at'}{formatDate(r.created_at)}
      {:else if col.key === 'total'}{formatMoney(r.total)}
      {:else}
        {(r as unknown as Record<string, string>)[col.key] ?? '-'}
      {/if}
    {/snippet}
  </DataTable>
{/if}

<Pager {page} {total} perPage={25} onpage={(p) => (page = p)} />

<ReceiveModal order={receiving} onclose={() => (receiving = null)} onreceived={load} />

{#if grnDetail}
  <Modal
    open
    size="lg"
    title={`GRN #${grnDetail.grn_no} · ${grnDetail.supplier}`}
    onclose={() => (grnDetail = null)}
  >
    <p class="muted">
      PO #{grnDetail.order_no} · {grnDetail.branch} · received {formatDate(grnDetail.received_at)}
      by {grnDetail.created_by_name || '-'}
      {#if grnDetail.note}· “{grnDetail.note}”{/if}
    </p>
    <DataTable
      columns={[
        { key: 'name', label: 'Product' },
        { key: 'qty', label: 'Qty', width: '80px', align: 'right' as const },
        { key: 'unit_cost', label: 'Cost', width: '110px', align: 'right' as const },
        { key: 'batch_no', label: 'Batch', width: '110px' },
        { key: 'expiry_date', label: 'Expiry', width: '110px' },
      ]}
      rows={grnDetail.items}
      rowKey={(i) => `${i.product_id}:${i.batch_no}`}
      empty="No lines."
    >
      {#snippet cell(i, col)}
        {#if col.key === 'unit_cost'}{formatMoney(i.unit_cost)}
        {:else if col.key === 'expiry_date'}{i.expiry_date ? formatDate(i.expiry_date) : '-'}
        {:else}{i[col.key as 'name' | 'qty' | 'batch_no'] ?? '-'}{/if}
      {/snippet}
    </DataTable>
    {#snippet footer()}<Button variant="ghost" onclick={() => (grnDetail = null)}>Close</Button>{/snippet}
  </Modal>
{/if}

{#if returnDetail}
  <Modal
    open
    size="lg"
    title={`Return #${returnDetail.return_no} · ${returnDetail.supplier}`}
    onclose={() => (returnDetail = null)}
  >
    <p class="muted">
      {returnDetail.branch} · posted {formatDate(returnDetail.created_at)}
      by {returnDetail.created_by_name || '-'}
      {#if returnDetail.reason}· {returnDetail.reason}{/if}
    </p>
    <DataTable
      columns={[
        { key: 'name', label: 'Product' },
        { key: 'qty', label: 'Qty', width: '80px', align: 'right' as const },
        { key: 'unit_cost', label: 'Cost', width: '110px', align: 'right' as const },
        { key: 'batch_no', label: 'Batch', width: '110px' },
      ]}
      rows={returnDetail.items}
      rowKey={(i) => `${i.product_id}:${i.batch_no}`}
      empty="No lines."
    >
      {#snippet cell(i, col)}
        {#if col.key === 'unit_cost'}{formatMoney(i.unit_cost)}
        {:else}{i[col.key as 'name' | 'qty' | 'batch_no'] ?? '-'}{/if}
      {/snippet}
    </DataTable>
    <div class="total">Credit note: <strong>{formatMoney(returnDetail.total)}</strong></div>
    {#snippet footer()}<Button variant="ghost" onclick={() => (returnDetail = null)}>Close</Button>{/snippet}
  </Modal>
{/if}

<Modal open={returnOpen} size="lg" title="Return stock to supplier" onclose={() => (returnOpen = false)}>
  <div class="form">
    <div class="row">
      <label class="fld grow">
        <span>Supplier</span>
        <Select bind:value={retForm.supplier_id}>
          <option value="">Pick a supplier…</option>
          {#each suppliers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
        </Select>
      </label>
      <label class="fld grow">
        <span>From branch</span>
        <Select bind:value={retForm.branch_id}>
          <option value="">Pick a branch…</option>
          {#each branches as b (b.id)}<option value={b.id}>{b.name}</option>{/each}
        </Select>
      </label>
    </div>
    <TextField label="Reason" bind:value={retForm.reason} placeholder="e.g. damaged, expired" />
    <div class="lines">
      <div class="head"><span>Product</span><span>Qty</span><span>Unit cost</span><span></span></div>
      {#each retLines as l, i (i)}
        <div class="line">
          <select bind:value={l.product_id}>
            <option value="">Product…</option>
            {#each products as p (p.id)}<option value={p.id}>{p.name} ({p.sku})</option>{/each}
          </select>
          <input type="number" step="any" min="0" placeholder="Qty" bind:value={l.qty} />
          <input type="number" step="any" min="0" placeholder="Cost" bind:value={l.unit_cost} />
          <Button variant="ghost" size="sm" onclick={() => (retLines = retLines.filter((_, j) => j !== i))}>
            <Icon name="x" size={13} />
          </Button>
        </div>
      {/each}
      <Button
        variant="ghost"
        size="sm"
        onclick={() => (retLines = [...retLines, { product_id: '', qty: '', unit_cost: '' }])}
      >
        + Add line
      </Button>
    </div>
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (returnOpen = false)}>Cancel</Button>
    <Button variant="primary" disabled={!retValid} loading={busy} onclick={postReturn}>Post return</Button>
  {/snippet}
</Modal>

<style>
  .tabs {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .tabs button {
    padding: 0.45rem 0.9rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    cursor: pointer;
  }
  .tabs button.active {
    background: var(--color-primary);
    border-color: var(--color-primary);
    color: #fff;
    font-weight: 600;
  }
  .muted {
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
  .total {
    text-align: right;
    margin-top: var(--space-3);
    font-size: var(--text-sm);
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .row {
    display: flex;
    gap: var(--space-3);
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--text-xs);
    color: var(--color-text-muted);
  }
  .fld.grow {
    flex: 1;
  }
  .lines {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .head,
  .line {
    display: grid;
    grid-template-columns: 1fr 100px 120px 36px;
    gap: 6px;
    align-items: center;
  }
  .head {
    font-size: var(--text-xs);
    color: var(--color-text-muted);
  }
  .line select,
  .line input {
    padding: 6px 8px;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    min-width: 0;
  }
</style>
