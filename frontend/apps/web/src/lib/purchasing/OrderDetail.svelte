<script lang="ts">
  // Purchase order detail: lines, received progress and lifecycle actions.
  import { ApiError } from '@mauzo/api-client';
  import { Badge, Button, DataTable, Modal, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { auth } from '#lib/auth.svelte.ts';
  import { purchasingApi, type PurchaseOrder } from '#lib/purchasing/api.ts';

  interface Props {
    order: PurchaseOrder | null;
    onclose: () => void;
    onchanged: () => void;
    onedit: (o: PurchaseOrder) => void;
  }
  let { order, onclose, onchanged, onedit }: Props = $props();

  let busy = $state(false);
  const canApprove = $derived(auth.can('purchasing.order.approve'));
  const canEdit = $derived(auth.can('purchasing.order.create'));

  const columns = [
    { key: 'name', label: 'Product' },
    { key: 'sku', label: 'SKU', width: '110px' },
    { key: 'qty', label: 'Ordered', width: '90px', align: 'right' as const },
    { key: 'received', label: 'Received', width: '90px', align: 'right' as const },
    { key: 'unit_cost', label: 'Unit cost', width: '110px', align: 'right' as const },
    { key: 'total', label: 'Total', width: '120px', align: 'right' as const },
  ];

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

  async function act(fn: () => Promise<unknown>, done: string) {
    busy = true;
    try {
      await fn();
      toast.success(done);
      onchanged();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Action failed');
    } finally {
      busy = false;
    }
  }

  function cancel() {
    const reason = window.prompt('Cancel reason (optional)') ?? '';
    if (!order) return;
    act(() => purchasingApi.cancelOrder(order.id, reason), 'Order cancelled');
  }
</script>

{#if order}
  <Modal open title={`PO #${order.order_no} · ${order.supplier}`} size="lg" {onclose}>
    <div class="meta">
      <Badge tone={tone(order.status)}>{order.status.replaceAll('_', ' ')}</Badge>
      <span>Branch: <strong>{order.branch}</strong></span>
      <span>Created {formatDate(order.created_at)} by {order.created_by_name || '-'}</span>
      {#if order.expected_date}<span>Expected {formatDate(order.expected_date)}</span>{/if}
      {#if order.approved_at}<span>Approved {formatDate(order.approved_at)}</span>{/if}
      {#if order.cancel_reason}<span>Cancelled: {order.cancel_reason}</span>{/if}
    </div>
    {#if order.notes}<p class="notes">{order.notes}</p>{/if}

    <DataTable {columns} rows={order.items} rowKey={(i) => i.line_no} empty="No lines.">
      {#snippet cell(i, col)}
        {#if col.key === 'received'}
          <Badge tone={Number(i.received_qty) >= Number(i.qty) ? 'success' : 'warning'}>
            {i.received_qty}
          </Badge>
        {:else if col.key === 'unit_cost' || col.key === 'total'}
          {formatMoney(i[col.key])}
        {:else}
          {i[col.key as 'name' | 'sku' | 'qty'] ?? '-'}
        {/if}
      {/snippet}
    </DataTable>

    <div class="total">Total: <strong>{formatMoney(order.total)}</strong></div>

    {#snippet footer()}
      {#if order.status === 'draft'}
        {#if canEdit}<Button variant="ghost" onclick={() => onedit(order!)}>Edit</Button>{/if}
        {#if canApprove}
          <Button
            variant="primary"
            loading={busy}
            onclick={() => act(() => purchasingApi.approveOrder(order!.id), 'Order approved')}
          >
            Approve
          </Button>
        {/if}
      {/if}
      {#if order.status === 'draft' || order.status === 'approved'}
        {#if canApprove}
          <Button variant="ghost" loading={busy} onclick={cancel}>Cancel order</Button>
        {/if}
      {/if}
      <Button variant="ghost" onclick={onclose}>Close</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
    align-items: center;
    font-size: var(--text-sm);
    color: var(--color-text-muted);
    margin-bottom: var(--space-3);
  }
  .notes {
    font-size: var(--text-sm);
    color: var(--color-text-muted);
    margin: 0 0 var(--space-3);
  }
  .total {
    text-align: right;
    margin-top: var(--space-3);
    font-size: var(--text-sm);
  }
</style>
