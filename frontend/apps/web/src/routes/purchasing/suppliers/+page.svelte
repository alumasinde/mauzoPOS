<script lang="ts">
  // Suppliers: vendor master data plus what we owe them (invoices, payments,
  // return credits) in one place.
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
    StatCard,
    TextField,
    toast,
  } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { auth } from '#lib/auth.svelte.ts';
  import {
    purchasingApi,
    type Supplier,
    type SupplierInput,
    type SupplierInvoice,
    type SupplierPayment,
  } from '#lib/purchasing/api.ts';

  let rows = $state<Supplier[]>([]);
  let total = $state(0);
  let page = $state(1);
  let loading = $state(true);
  let busy = $state(false);
  let status = $state('');
  let q = $state('');

  let editing = $state<Supplier | 'new' | null>(null);
  let form = $state<SupplierInput>({
    code: '',
    name: '',
    contact_name: '',
    phone: '',
    email: '',
    kra_pin: '',
    address: '',
    payment_terms: '',
    notes: null,
  });

  let detail = $state<Supplier | null>(null);
  let invoices = $state<SupplierInvoice[]>([]);
  let payments = $state<SupplierPayment[]>([]);
  let invForm = $state({ invoice_no: '', invoice_date: '', due_date: '', amount: '', note: '' });
  let payForm = $state({ invoice_id: '', method: 'bank', amount: '', reference: '' });
  let detailBusy = $state(false);

  const canManage = $derived(auth.can('purchasing.supplier.manage'));

  const columns = [
    { key: 'name', label: 'Supplier' },
    { key: 'contact', label: 'Contact', width: '200px' },
    { key: 'terms', label: 'Terms', width: '110px' },
    { key: 'invoiced', label: 'Invoiced', width: '120px', align: 'right' as const },
    { key: 'balance', label: 'Balance', width: '120px', align: 'right' as const },
    { key: 'status', label: 'Status', width: '100px' },
    { key: 'actions', label: '', width: '150px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      const res = await purchasingApi.suppliers({ status, q }, page);
      rows = res.data ?? [];
      total = res.meta.total;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load suppliers');
    } finally {
      loading = false;
    }
  }

  function openForm(s: Supplier | 'new') {
    editing = s;
    form =
      s === 'new'
        ? {
            code: '',
            name: '',
            contact_name: '',
            phone: '',
            email: '',
            kra_pin: '',
            address: '',
            payment_terms: '',
            notes: null,
          }
        : {
            code: s.code,
            name: s.name,
            contact_name: s.contact_name,
            phone: s.phone,
            email: s.email,
            kra_pin: s.kra_pin,
            address: s.address,
            payment_terms: s.payment_terms,
            notes: s.notes,
          };
  }

  async function save() {
    if (!editing || !form.name.trim()) return;
    busy = true;
    try {
      if (editing === 'new') {
        await purchasingApi.createSupplier(form);
        toast.success('Supplier created');
      } else {
        await purchasingApi.updateSupplier(editing.id, form);
        toast.success('Supplier updated');
      }
      editing = null;
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not save the supplier');
    } finally {
      busy = false;
    }
  }

  async function archive(s: Supplier) {
    busy = true;
    try {
      await purchasingApi.archiveSupplier(s.id);
      toast.success(`${s.name} archived`);
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not archive');
    } finally {
      busy = false;
    }
  }

  async function openDetail(s: Supplier) {
    detail = rows.find((r) => r.id === s.id) ?? s;
    detailBusy = true;
    try {
      const [inv, pay] = await Promise.all([
        purchasingApi.invoices({ supplier_id: s.id }, 1),
        purchasingApi.payments({ supplier_id: s.id }, 1),
      ]);
      invoices = inv.data ?? [];
      payments = pay.data ?? [];
      invForm = {
        invoice_no: '',
        invoice_date: new Date().toISOString().slice(0, 10),
        due_date: '',
        amount: '',
        note: '',
      };
      payForm = { invoice_id: '', method: 'bank', amount: '', reference: '' };
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load supplier detail');
    } finally {
      detailBusy = false;
    }
  }

  async function recordInvoice() {
    if (!detail || !invForm.invoice_no || !invForm.amount) return;
    detailBusy = true;
    try {
      await purchasingApi.createInvoice({
        supplier_id: detail.id,
        invoice_no: invForm.invoice_no,
        invoice_date: invForm.invoice_date,
        due_date: invForm.due_date || undefined,
        amount: String(invForm.amount),
        note: invForm.note,
      });
      toast.success('Invoice recorded');
      await load();
      if (detail) await openDetail(detail);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not record the invoice');
      detailBusy = false;
    }
  }

  async function recordPayment() {
    if (!detail || !payForm.amount) return;
    detailBusy = true;
    try {
      await purchasingApi.recordPayment({
        supplier_id: detail.id,
        invoice_id: payForm.invoice_id || undefined,
        method: payForm.method,
        amount: String(payForm.amount),
        reference: payForm.reference,
      });
      toast.success('Payment recorded');
      await load();
      if (detail) await openDetail(detail);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not record the payment');
      detailBusy = false;
    }
  }

  async function voidInvoice(inv: SupplierInvoice) {
    detailBusy = true;
    try {
      await purchasingApi.voidInvoice(inv.id);
      toast.success(`Invoice ${inv.invoice_no} voided`);
      await load();
      if (detail) await openDetail(detail);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not void the invoice');
      detailBusy = false;
    }
  }

  const openInvoices = $derived(invoices.filter((i) => i.status === 'unpaid' || i.status === 'partial'));

  $effect(() => {
    void status;
    void q;
    void page;
    void load();
  });
</script>

<PageHeader title="Suppliers" icon="truck" sub="Vendors, balances, invoices and payments.">
  {#snippet actions()}
    {#if canManage}
      <Button variant="primary" onclick={() => openForm('new')}>
        <Icon name="plus" size={16} /> New supplier
      </Button>
    {/if}
  {/snippet}
</PageHeader>

<div class="filters">
  <input class="search" placeholder="Search name, code, phone…" bind:value={q} oninput={() => (page = 1)} />
  <Select bind:value={status} onchange={() => (page = 1)}>
    <option value="">Active</option>
    <option value="archived">Archived</option>
    <option value="all">All</option>
  </Select>
</div>

<DataTable {columns} {rows} rowKey={(s) => s.id} {loading} empty="No suppliers yet." onrowclick={openDetail}>
  {#snippet cell(s: Supplier, col)}
    {#if col.key === 'name'}<strong>{s.name}</strong>{#if s.code}
        <span class="muted">· {s.code}</span>{/if}
    {:else if col.key === 'contact'}
      {s.contact_name || s.phone || s.email || '—'}
    {:else if col.key === 'terms'}{s.payment_terms || '—'}
    {:else if col.key === 'invoiced'}{formatMoney(s.invoiced)}
    {:else if col.key === 'balance'}
      <Badge tone={Number(s.balance) > 0 ? 'warning' : 'success'}>{formatMoney(s.balance)}</Badge>
    {:else if col.key === 'status'}
      <Badge tone={s.status === 'active' ? 'success' : 'neutral'}>{s.status}</Badge>
    {:else if col.key === 'actions'}
      <span class="acts">
        {#if canManage}
          <Button
            size="sm"
            variant="ghost"
            onclick={(e) => {
              e.stopPropagation();
              openForm(s);
            }}
          >
            Edit
          </Button>
          {#if s.status === 'active'}
            <Button
              size="sm"
              variant="ghost"
              loading={busy}
              onclick={(e) => {
                e.stopPropagation();
                void archive(s);
              }}
            >
              Archive
            </Button>
          {/if}
        {/if}
      </span>
    {/if}
  {/snippet}
</DataTable>

<Pager {page} {total} perPage={25} onpage={(p) => (page = p)} />

<Modal
  open={editing !== null}
  title={editing === 'new' ? 'New supplier' : 'Edit supplier'}
  onclose={() => (editing = null)}
>
  <div class="form">
    <div class="pair">
      <TextField label="Code" bind:value={form.code} placeholder="e.g. SUP-01" />
      <TextField label="Name *" bind:value={form.name} placeholder="Supplier name" />
    </div>
    <div class="pair">
      <TextField label="Contact person" bind:value={form.contact_name} />
      <TextField label="Phone" bind:value={form.phone} />
    </div>
    <div class="pair">
      <TextField label="Email" type="email" bind:value={form.email} />
      <TextField label="KRA PIN" bind:value={form.kra_pin} />
    </div>
    <div class="pair">
      <TextField label="Payment terms" bind:value={form.payment_terms} placeholder="e.g. Net 30" />
      <TextField label="Address" bind:value={form.address} />
    </div>
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (editing = null)}>Cancel</Button>
    <Button variant="primary" disabled={!form.name.trim()} loading={busy} onclick={save}>Save</Button>
  {/snippet}
</Modal>

{#if detail}
  <Modal open size="lg" title={detail.name} onclose={() => (detail = null)}>
    <div class="cards">
      <StatCard label="Invoiced" value={formatMoney(detail.invoiced)} icon="file" tone="blue" />
      <StatCard label="Paid" value={formatMoney(detail.paid)} icon="check-circle" tone="green" />
      <StatCard label="Return credit" value={formatMoney(detail.return_credit)} icon="undo" tone="blue" />
      <StatCard
        label="Balance"
        value={formatMoney(detail.balance)}
        icon="wallet"
        tone={Number(detail.balance) > 0 ? 'red' : 'green'}
      />
    </div>

    {#if canManage}
      <div class="panels">
        <section>
          <h3>Record invoice</h3>
          <div class="mini">
            <input placeholder="Invoice no." bind:value={invForm.invoice_no} />
            <input type="date" title="Invoice date" bind:value={invForm.invoice_date} />
            <input type="date" title="Due date" bind:value={invForm.due_date} />
            <input type="number" step="any" min="0" placeholder="Amount" bind:value={invForm.amount} />
            <Button
              size="sm"
              variant="primary"
              loading={detailBusy}
              disabled={!invForm.invoice_no || !invForm.amount}
              onclick={recordInvoice}
            >
              Add
            </Button>
          </div>
        </section>
        <section>
          <h3>Record payment</h3>
          <div class="mini">
            <select bind:value={payForm.invoice_id}>
              <option value="">On account</option>
              {#each openInvoices as i (i.id)}
                <option value={i.id}>
                  {i.invoice_no} · due {formatMoney(String(Number(i.amount) - Number(i.paid)))}
                </option>
              {/each}
            </select>
            <select bind:value={payForm.method}>
              <option value="bank">Bank</option>
              <option value="mpesa">M-Pesa</option>
              <option value="cash">Cash</option>
              <option value="cheque">Cheque</option>
            </select>
            <input type="number" step="any" min="0" placeholder="Amount" bind:value={payForm.amount} />
            <input placeholder="Reference" bind:value={payForm.reference} />
            <Button
              size="sm"
              variant="primary"
              loading={detailBusy}
              disabled={!payForm.amount}
              onclick={recordPayment}
            >
              Pay
            </Button>
          </div>
        </section>
      </div>
    {/if}

    <h3 class="sect">Invoices</h3>
    <DataTable
      columns={[
        { key: 'invoice_no', label: 'No.' },
        { key: 'invoice_date', label: 'Date', width: '110px' },
        { key: 'due_date', label: 'Due', width: '110px' },
        { key: 'amount', label: 'Amount', width: '110px', align: 'right' as const },
        { key: 'paid', label: 'Paid', width: '110px', align: 'right' as const },
        { key: 'status', label: 'Status', width: '90px' },
        { key: 'x', label: '', width: '70px', align: 'right' as const },
      ]}
      rows={invoices}
      rowKey={(i) => i.id}
      loading={detailBusy}
      empty="No invoices."
    >
      {#snippet cell(i: SupplierInvoice, col)}
        {#if col.key === 'invoice_date' || col.key === 'due_date'}
          {i[col.key] ? formatDate(i[col.key]!) : '—'}
        {:else if col.key === 'amount' || col.key === 'paid'}
          {formatMoney(i[col.key])}
        {:else if col.key === 'status'}
          <Badge tone={i.status === 'paid' ? 'success' : i.status === 'voided' ? 'neutral' : 'warning'}>
            {i.status}
          </Badge>
        {:else if col.key === 'x'}
          {#if canManage && i.status !== 'voided' && i.status !== 'paid'}
            <Button size="sm" variant="ghost" onclick={() => voidInvoice(i)}>Void</Button>
          {/if}
        {:else}
          {i[col.key as 'invoice_no']}
        {/if}
      {/snippet}
    </DataTable>

    <h3 class="sect">Payments</h3>
    <DataTable
      columns={[
        { key: 'payment_no', label: 'No.', width: '70px' },
        { key: 'paid_at', label: 'Paid', width: '110px' },
        { key: 'method', label: 'Method', width: '90px' },
        { key: 'reference', label: 'Ref' },
        { key: 'invoice_no', label: 'Invoice', width: '110px' },
        { key: 'amount', label: 'Amount', width: '110px', align: 'right' as const },
      ]}
      rows={payments}
      rowKey={(p) => p.id}
      loading={detailBusy}
      empty="No payments."
    >
      {#snippet cell(p: SupplierPayment, col)}
        {#if col.key === 'paid_at'}{formatDate(p.paid_at)}
        {:else if col.key === 'amount'}{formatMoney(p.amount)}
        {:else}{p[col.key as 'reference'] ?? '—'}{/if}
      {/snippet}
    </DataTable>

    {#snippet footer()}
      <Button variant="ghost" onclick={() => (detail = null)}>Close</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  .filters {
    display: flex;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .search {
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    min-width: 240px;
  }
  .muted {
    color: var(--color-text-muted);
    font-weight: 400;
  }
  .acts {
    display: flex;
    gap: var(--space-2);
    justify-content: flex-end;
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--space-3);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .panels {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--space-4);
    margin-bottom: var(--space-4);
  }
  .panels h3,
  .sect {
    font-size: var(--text-sm);
    margin: 0 0 var(--space-2);
  }
  .sect {
    margin-top: var(--space-4);
  }
  .mini {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }
  .mini input,
  .mini select {
    padding: 6px 8px;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    min-width: 0;
  }
</style>
