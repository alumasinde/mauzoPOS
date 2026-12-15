<script lang="ts">
  // Purchase order create/edit modal. Draft orders can be edited in full.
  import { ApiError } from '@mauzo/api-client';
  import { Button, Icon, Modal, Select, TextField, toast } from '@mauzo/ui';
  import type { Branch, Product } from '@mauzo/types';
  import { purchasingApi, type OrderInput, type PurchaseOrder, type Supplier } from '#lib/purchasing/api.ts';

  interface Line {
    product_id: string;
    qty: string;
    unit_cost: string;
  }

  interface Props {
    order: PurchaseOrder | 'new' | null;
    suppliers: Supplier[];
    branches: Branch[];
    products: Product[];
    onclose: () => void;
    onsaved: () => void;
  }
  let { order, suppliers, branches, products, onclose, onsaved }: Props = $props();

  let supplierId = $state('');
  let branchId = $state('');
  let expectedDate = $state('');
  let notes = $state('');
  let lines = $state<Line[]>([]);
  let busy = $state(false);

  $effect(() => {
    if (order === null) return;
    if (order === 'new') {
      supplierId = '';
      branchId = branches[0]?.id ?? '';
      expectedDate = '';
      notes = '';
      lines = [{ product_id: '', qty: '', unit_cost: '' }];
    } else {
      supplierId = order.supplier_id;
      branchId = branches.find((b) => b.name === order.branch)?.id ?? '';
      expectedDate = order.expected_date?.slice(0, 10) ?? '';
      notes = order.notes;
      lines = order.items.map((i) => ({
        product_id: i.product_id,
        qty: i.qty,
        unit_cost: i.unit_cost,
      }));
    }
  });

  const valid = $derived(
    supplierId !== '' &&
      branchId !== '' &&
      lines.length > 0 &&
      lines.every((l) => l.product_id && Number(l.qty) > 0),
  );

  function setCost(i: number) {
    const l = lines[i];
    if (!l || l.unit_cost || !l.product_id) return;
    const p = products.find((x) => x.id === l.product_id);
    if (p?.cost) lines[i] = { product_id: l.product_id, qty: l.qty, unit_cost: p.cost };
  }

  async function save() {
    busy = true;
    try {
      const body: OrderInput = {
        supplier_id: supplierId,
        branch_id: branchId,
        expected_date: expectedDate || undefined,
        notes,
        items: lines.map((l) => ({
          product_id: l.product_id,
          qty: String(l.qty),
          unit_cost: l.unit_cost !== '' && l.unit_cost != null ? String(l.unit_cost) : undefined,
        })),
      };
      if (order === 'new') {
        await purchasingApi.createOrder(body);
        toast.success('Purchase order created');
      } else if (order) {
        await purchasingApi.updateOrder(order.id, body);
        toast.success('Purchase order updated');
      }
      onsaved();
      onclose();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not save the order');
    } finally {
      busy = false;
    }
  }
</script>

<Modal
  open={order !== null}
  size="lg"
  title={order === 'new' ? 'New purchase order' : order ? `Edit PO #${order.order_no}` : ''}
  {onclose}
>
  <div class="form">
    <div class="row">
      <label class="fld grow">
        <span>Supplier</span>
        <Select bind:value={supplierId}>
          <option value="">Pick a supplier…</option>
          {#each suppliers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
        </Select>
      </label>
      <label class="fld grow">
        <span>Deliver to branch</span>
        <Select bind:value={branchId}>
          <option value="">Pick a branch…</option>
          {#each branches as b (b.id)}<option value={b.id}>{b.name}</option>{/each}
        </Select>
      </label>
      <label class="fld">
        <span>Expected date</span>
        <input type="date" bind:value={expectedDate} />
      </label>
    </div>

    <div class="lines">
      <div class="head">
        <span>Product</span><span>Qty</span><span>Unit cost</span><span></span>
      </div>
      {#each lines as l, i (i)}
        <div class="line">
          <select bind:value={l.product_id} onchange={() => setCost(i)}>
            <option value="">Product…</option>
            {#each products as p (p.id)}<option value={p.id}>{p.name} ({p.sku})</option>{/each}
          </select>
          <input type="number" step="any" min="0" placeholder="Qty" bind:value={l.qty} />
          <input type="number" step="any" min="0" placeholder="Cost" bind:value={l.unit_cost} />
          <Button variant="ghost" size="sm" onclick={() => (lines = lines.filter((_, j) => j !== i))}>
            <Icon name="x" size={13} />
          </Button>
        </div>
      {/each}
      <Button
        variant="ghost"
        size="sm"
        onclick={() => (lines = [...lines, { product_id: '', qty: '', unit_cost: '' }])}
      >
        + Add line
      </Button>
    </div>

    <TextField label="Notes" bind:value={notes} placeholder="Optional" />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={onclose}>Cancel</Button>
    <Button variant="primary" disabled={!valid} loading={busy} onclick={save}>
      {order === 'new' ? 'Create order' : 'Save changes'}
    </Button>
  {/snippet}
</Modal>

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .row {
    display: flex;
    gap: var(--space-3);
    align-items: end;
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
  .fld input {
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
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
