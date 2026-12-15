<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import type { Customer } from '@mauzo/types';
  import { Badge, Button, DataTable, Icon, Modal, Select, TextField, toast, PageHeader } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';
  import {
    createDelivery,
    listDeliveries,
    updateDelivery,
    type DeliveryOrder,
    type DeliveryStatus,
  } from '#lib/delivery/api.ts';

  let rows = $state<DeliveryOrder[]>([]);
  let loading = $state(true);
  let status = $state('');
  let customers = $state<Customer[]>([]);

  const canManage = $derived(auth.can('delivery.order.manage'));

  let formOpen = $state(false);
  let form = $state({
    customer_id: '',
    sale_id: '',
    address: '',
    phone: '',
    rider_name: '',
    rider_phone: '',
    fee: '',
    note: '',
  });
  let saving = $state(false);
  let moving = $state('');

  const columns = [
    { key: 'order', label: 'Delivery' },
    { key: 'customer', label: 'Customer' },
    { key: 'address', label: 'Address' },
    { key: 'rider', label: 'Rider' },
    { key: 'fee', label: 'Fee', width: '110px', align: 'right' as const },
    { key: 'status', label: 'Status', width: '110px' },
    { key: 'actions', label: '', width: '200px', align: 'right' as const },
  ];

  function tone(s: DeliveryStatus): 'neutral' | 'success' | 'warning' | 'info' | 'danger' {
    switch (s) {
      case 'pending':
        return 'warning';
      case 'dispatched':
        return 'info';
      case 'delivered':
        return 'success';
      default:
        return 'danger';
    }
  }

  async function load() {
    loading = true;
    try {
      rows = await listDeliveries(status || undefined);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load deliveries');
    } finally {
      loading = false;
    }
  }

  function openForm() {
    form = {
      customer_id: '',
      sale_id: '',
      address: '',
      phone: '',
      rider_name: '',
      rider_phone: '',
      fee: '',
      note: '',
    };
    formOpen = true;
  }

  async function save() {
    saving = true;
    try {
      await createDelivery({
        customer_id: form.customer_id || undefined,
        sale_id: form.sale_id.trim() || undefined,
        address: form.address,
        phone: form.phone,
        rider_name: form.rider_name,
        rider_phone: form.rider_phone,
        fee: form.fee || undefined,
        note: form.note,
      });
      toast.success('Delivery created');
      formOpen = false;
      load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Save failed');
    } finally {
      saving = false;
    }
  }

  async function move(o: DeliveryOrder, to: DeliveryStatus) {
    if (moving) return;
    moving = o.public_id;
    try {
      await updateDelivery(o.public_id, {
        address: o.address,
        phone: o.phone,
        rider_name: o.rider_name,
        rider_phone: o.rider_phone,
        fee: o.fee,
        note: o.note,
        status: to,
      });
      toast.success(`Marked ${to.replaceAll('_', ' ')}`);
      load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Update failed');
    } finally {
      moving = '';
    }
  }

  onMount(async () => {
    customers = await api.get<Customer[]>('/api/v1/t/customers').catch(() => [] as Customer[]);
    await load();
  });
</script>

<PageHeader title="Deliveries" icon="truck" sub="Delivery orders, riders and fees">
  {#snippet actions()}
    {#if canManage}<Button variant="primary" onclick={openForm}>
        <Icon name="plus" size={14} /> New delivery
      </Button>{/if}
  {/snippet}
</PageHeader>

<div class="tabs">
  {#each ['', 'pending', 'dispatched', 'delivered', 'failed', 'cancelled'] as t (t)}
    <button
      class:active={status === t}
      onclick={() => {
        status = t;
        load();
      }}
    >
      {t === '' ? 'All' : t.replaceAll('_', ' ')}
    </button>
  {/each}
</div>

<DataTable {columns} {rows} rowKey={(o) => o.public_id} {loading} empty="No delivery orders.">
  {#snippet cell(o: DeliveryOrder, col)}
    {#if col.key === 'order'}
      <strong>#{o.public_id}</strong>
      {#if o.sale_public}<div class="dim">
          sale {o.sale_public}{o.sale_total ? ` · ${formatMoney(o.sale_total)}` : ''}
        </div>{/if}
      <div class="dim">{formatDate(o.created_at)}</div>
    {:else if col.key === 'customer'}
      {o.customer_name ?? '-'}{#if o.phone}<div class="dim">{o.phone}</div>{/if}
    {:else if col.key === 'address'}
      {o.address}
      {#if o.note}<div class="dim">{o.note}</div>{/if}
    {:else if col.key === 'rider'}
      {o.rider_name || '-'}{#if o.rider_phone}<div class="dim">{o.rider_phone}</div>{/if}
    {:else if col.key === 'fee'}
      <span class="num">{formatMoney(o.fee)}</span>
    {:else if col.key === 'status'}
      <Badge tone={tone(o.status)}>{o.status.replaceAll('_', ' ')}</Badge>
    {:else if col.key === 'actions'}
      {#if canManage}
        <span class="actions">
          {#if o.status === 'pending'}<Button
              size="sm"
              disabled={moving === o.public_id}
              onclick={() => move(o, 'dispatched')}
            >
              Dispatch
            </Button>{/if}
          {#if o.status === 'dispatched'}<Button
              size="sm"
              disabled={moving === o.public_id}
              onclick={() => move(o, 'delivered')}
            >
              Delivered
            </Button>{/if}
          {#if o.status === 'dispatched'}<Button
              size="sm"
              variant="ghost"
              disabled={moving === o.public_id}
              onclick={() => move(o, 'failed')}
            >
              Failed
            </Button>{/if}
          {#if o.status === 'pending' || o.status === 'dispatched' || o.status === 'failed'}
            <Button
              size="sm"
              variant="ghost"
              disabled={moving === o.public_id}
              onclick={() => move(o, 'cancelled')}
            >
              Cancel
            </Button>{/if}
          {#if o.status === 'failed'}<Button
              size="sm"
              disabled={moving === o.public_id}
              onclick={() => move(o, 'dispatched')}
            >
              Retry
            </Button>{/if}
        </span>
      {/if}
    {/if}
  {/snippet}
</DataTable>

<Modal bind:open={formOpen} title="New delivery" size="lg">
  <div class="grid">
    <label class="fld">
      <span>Customer</span>
      <Select bind:value={form.customer_id}>
        <option value="">Walk-in / none</option>
        {#each customers as c (c.id)}<option value={c.id}>
            {c.name}{c.phone ? ` · ${c.phone}` : ''}
          </option>{/each}
      </Select>
    </label>
    <TextField label="Sale reference (optional)" bind:value={form.sale_id} placeholder="sale public id" />
    <TextField label="Address *" bind:value={form.address} />
    <TextField label="Phone" bind:value={form.phone} />
    <TextField label="Rider name" bind:value={form.rider_name} />
    <TextField label="Rider phone" bind:value={form.rider_phone} />
    <TextField label="Fee (KSh)" bind:value={form.fee} placeholder="0.00" />
    <TextField label="Note" bind:value={form.note} />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (formOpen = false)}>Cancel</Button>
    <Button variant="primary" disabled={saving || !form.address.trim()} onclick={save}>Create</Button>
  {/snippet}
</Modal>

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
