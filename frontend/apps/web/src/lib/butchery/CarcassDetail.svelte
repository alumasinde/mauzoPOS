<script lang="ts">
  // Carcass detail modal: summary, breakdown lines and the record-a-cut form.
  import { ApiError } from '@mauzo/api-client';
  import type { Product } from '@mauzo/types';
  import { Badge, Button, Modal, Select, TextField, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { addBreakdown, closeCarcass, type CarcassDetail } from './api.ts';

  let {
    detail,
    products,
    canManage,
    onclose,
    onupdated,
  }: {
    detail: CarcassDetail | null;
    products: Product[];
    canManage: boolean;
    onclose: () => void;
    onupdated: (d: CarcassDetail) => void;
  } = $props();

  let cut = $state({ product_id: '', qty_kg: '', expected_pct: '', note: '', close: false });
  let cutting = $state(false);
  let lastId = '';

  // Reset the cut form when a different carcass opens.
  $effect(() => {
    const id = detail?.carcass.public_id ?? '';
    if (id !== lastId) {
      lastId = id;
      cut = { product_id: '', qty_kg: '', expected_pct: '', note: '', close: false };
    }
  });

  async function recordBreakdown() {
    if (!detail) return;
    cutting = true;
    try {
      const d = await addBreakdown(detail.carcass.public_id, {
        product_id: cut.product_id,
        qty_kg: cut.qty_kg,
        expected_pct: cut.expected_pct || undefined,
        note: cut.note,
        close: cut.close,
      });
      toast.success('Breakdown recorded - stock posted');
      cut = { product_id: '', qty_kg: '', expected_pct: '', note: '', close: false };
      onupdated(d);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Breakdown failed');
    } finally {
      cutting = false;
    }
  }

  async function close() {
    if (!detail) return;
    try {
      const d = await closeCarcass(detail.carcass.public_id);
      toast.success('Carcass closed');
      onupdated(d);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Close failed');
    }
  }
</script>

<Modal open={detail !== null} title="Carcass {detail?.carcass.public_id ?? ''}" size="lg" {onclose}>
  {#if detail}
    <div class="summary">
      <div><span class="dim">Product</span><strong>{detail.carcass.product_name}</strong></div>
      <div>
        <span class="dim">Weight</span><strong>{Number(detail.carcass.weight_kg).toFixed(3)} kg</strong>
      </div>
      <div><span class="dim">Cost</span><strong>{formatMoney(detail.carcass.cost)}</strong></div>
      <div>
        <span class="dim">Cost / kg</span><strong>
          {detail.cost_per_kg ? formatMoney(detail.cost_per_kg) : '-'}
        </strong>
      </div>
      <div><span class="dim">Used</span><strong>{detail.used_kg} kg</strong></div>
      <div>
        <span class="dim">Yield</span><strong>{detail.yield_pct ? `${detail.yield_pct}%` : '-'}</strong>
      </div>
      <div>
        <span class="dim">Status</span><Badge tone={detail.carcass.status === 'open' ? 'info' : 'neutral'}>
          {detail.carcass.status}
        </Badge>
      </div>
    </div>

    <h4>Breakdowns</h4>
    {#if detail.breakdowns.length === 0}
      <p class="dim">No cuts recorded yet.</p>
    {:else}
      <table class="lines">
        <thead>
          <tr>
            <th>Cut</th><th class="r">Qty (kg)</th><th class="r">Expected %</th><th>Note</th><th>At</th>
          </tr>
        </thead>
        <tbody>
          {#each detail.breakdowns as b (b.id)}
            <tr>
              <td>{b.product_name} <span class="dim">{b.product_sku}</span></td>
              <td class="r num">{Number(b.qty_kg).toFixed(3)}</td>
              <td class="r num">{b.expected_pct ?? '-'}</td>
              <td>{b.note || '-'}</td>
              <td class="dim">{formatDate(b.created_at)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}

    {#if detail.carcass.status === 'open' && canManage}
      <h4>Record a cut</h4>
      <div class="grid">
        <label class="fld">
          <span>Cut product *</span>
          <Select bind:value={cut.product_id}>
            <option value="">Choose the cut (e.g. Beef fillet)</option>
            {#each products.filter((p) => p.track_stock && p.sell_by === 'weight' && p.sku !== detail?.carcass.product_sku) as p (p.id)}<option
                value={p.id}
              >
                {p.name} ({p.sku})
              </option>{/each}
          </Select>
        </label>
        <TextField label="Qty (kg) *" bind:value={cut.qty_kg} placeholder="0.000" />
        <TextField label="Expected yield %" bind:value={cut.expected_pct} placeholder="optional" />
        <TextField label="Note" bind:value={cut.note} />
      </div>
      <label class="close-line">
        <input type="checkbox" bind:checked={cut.close} /> Close the carcass after this line
      </label>
    {/if}
  {/if}
  {#snippet footer()}
    {#if detail?.carcass.status === 'open' && canManage}
      <Button variant="ghost" onclick={close}>Close carcass</Button>
      <Button variant="primary" disabled={cutting || !cut.product_id} onclick={recordBreakdown}>
        Record cut
      </Button>
    {/if}
  {/snippet}
</Modal>

<style>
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
  .summary {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 0.8rem;
    margin-bottom: 1rem;
  }
  .summary > div {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .dim {
    color: var(--color-text-muted);
    font-size: 0.8rem;
  }
  h4 {
    margin: 1rem 0 0.4rem;
    font-size: 0.85rem;
    color: var(--color-text);
  }
  .lines {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
  }
  .lines th,
  .lines td {
    text-align: left;
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--color-border);
  }
  .lines .r {
    text-align: right;
  }
  .close-line {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin-top: 0.6rem;
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }
</style>
