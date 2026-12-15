<script lang="ts">
  // Receive goods against an approved PO: per-line qty, cost, batch and expiry,
  // into a chosen stock location. Posts a GRN.
  import { ApiError } from '@mauzo/api-client';
  import { Button, Modal, Select, TextField, toast } from '@mauzo/ui';
  import type { StockLocation } from '@mauzo/types';
  import { api } from '#lib/api.ts';
  import { branch } from '#lib/branch.svelte.ts';
  import { purchasingApi, type PurchaseOrder, type ReceiveItemInput } from '#lib/purchasing/api.ts';

  interface Line {
    product_id: string;
    variant_id: string | null;
    name: string;
    remaining: number;
    qty: string;
    unit_cost: string;
    batch_no: string;
    expiry: string;
  }

  interface Props {
    order: PurchaseOrder | null;
    onclose: () => void;
    onreceived: () => void;
  }
  let { order, onclose, onreceived }: Props = $props();

  let lines = $state<Line[]>([]);
  let locations = $state<StockLocation[]>([]);
  let locationId = $state('');
  let note = $state('');
  let busy = $state(false);

  $effect(() => {
    if (!order) return;
    note = '';
    lines = order.items
      .filter((i) => Number(i.qty) > Number(i.received_qty))
      .map((i) => ({
        product_id: i.product_id,
        variant_id: i.variant_id,
        name: i.name,
        remaining: Number(i.qty) - Number(i.received_qty),
        qty: String(Number(i.qty) - Number(i.received_qty)),
        unit_cost: i.unit_cost,
        batch_no: '',
        expiry: '',
      }));
    void loadLocations();
  });

  async function loadLocations() {
    try {
      const b = branch.id ?? '';
      locations = await api.get<StockLocation[]>(
        `/api/v1/t/inventory/locations${b ? `?branch_id=${b}` : ''}`,
      );
      locationId = locations[0]?.id ?? '';
    } catch {
      locations = [];
      locationId = '';
    }
  }

  const valid = $derived(
    lines.length > 0 &&
      lines.some((l) => Number(l.qty) > 0) &&
      lines.every((l) => Number(l.qty) <= l.remaining || Number(l.qty) <= 0),
  );

  async function post() {
    if (!order) return;
    busy = true;
    try {
      const items: ReceiveItemInput[] = lines
        .filter((l) => Number(l.qty) > 0)
        .map((l) => ({
          product_id: l.product_id,
          variant_id: l.variant_id ?? undefined,
          qty: String(l.qty),
          unit_cost: l.unit_cost !== '' && l.unit_cost != null ? String(l.unit_cost) : undefined,
          location_id: locationId || undefined,
          batch_no: l.batch_no || undefined,
          expiry: l.expiry || undefined,
        }));
      await purchasingApi.receive(order.id, note, items);
      toast.success('Goods received, stock updated');
      onreceived();
      onclose();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not post the GRN');
    } finally {
      busy = false;
    }
  }
</script>

{#if order}
  <Modal open size="lg" title={`Receive · PO #${order.order_no} (${order.supplier})`} {onclose}>
    <div class="form">
      <label class="fld">
        <span>Into location</span>
        <Select bind:value={locationId}>
          <option value="">Branch default</option>
          {#each locations as loc (loc.id)}<option value={loc.id}>{loc.name}</option>{/each}
        </Select>
      </label>

      <div class="lines">
        <div class="head">
          <span>Product</span><span>Remaining</span><span>Receiving</span>
          <span>Cost</span><span>Batch</span><span>Expiry</span>
        </div>
        {#each lines as l (l.product_id + (l.variant_id ?? ''))}
          <div class="line">
            <span class="name">{l.name}</span>
            <span class="num">{l.remaining}</span>
            <input
              type="number"
              step="any"
              min="0"
              max={l.remaining}
              class:over={Number(l.qty) > l.remaining}
              bind:value={l.qty}
            />
            <input type="number" step="any" min="0" bind:value={l.unit_cost} />
            <input type="text" placeholder="Batch" bind:value={l.batch_no} />
            <input type="date" bind:value={l.expiry} />
          </div>
        {/each}
        {#if lines.length === 0}
          <p class="muted">Everything on this order is already received.</p>
        {/if}
      </div>

      <TextField label="Note" bind:value={note} placeholder="Delivery note, e.g. lorry no." />
    </div>
    {#snippet footer()}
      <Button variant="ghost" onclick={onclose}>Cancel</Button>
      <Button variant="primary" disabled={!valid} loading={busy} onclick={post}>Post GRN</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--text-xs);
    color: var(--color-text-muted);
    max-width: 280px;
  }
  .lines {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .head,
  .line {
    display: grid;
    grid-template-columns: 1fr 80px 90px 100px 110px 130px;
    gap: 6px;
    align-items: center;
  }
  .head {
    font-size: var(--text-xs);
    color: var(--color-text-muted);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .line input {
    padding: 6px 8px;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    min-width: 0;
  }
  .line input.over {
    border-color: var(--color-danger);
  }
  .muted {
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
</style>
