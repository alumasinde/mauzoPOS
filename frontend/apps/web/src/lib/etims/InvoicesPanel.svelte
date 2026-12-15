<script lang="ts">
  // Every fiscal invoice (sales, and credit notes for refunds and voids)
  // with its KRA status. Refused ones can be fixed and resent.
  import { Badge, Button, DataTable, Modal, Pager, Select, TextField, toast } from '@mauzo/ui';
  import { formatDate, formatMoney } from '@mauzo/utils';
  import { ApiError } from '@mauzo/api-client';
  import { auth } from '#lib/auth.svelte.ts';
  import { etimsApi, KIND_LABEL, STATUS_LABEL, STATUS_TONE, type EtimsInvoice } from './api.ts';

  let { status = $bindable('all'), onchanged }: { status?: string; onchanged: () => void } = $props();

  const PER_PAGE = 25;
  let rows = $state<EtimsInvoice[]>([]);
  let total = $state(0);
  let page = $state(1);
  let search = $state('');
  let loading = $state(true);
  let retrying = $state(0);
  let detail = $state<EtimsInvoice | null>(null);
  let detailOpen = $state(false);

  const canRetry = $derived(auth.can('etims.invoice.retry'));
  const columns = [
    { key: 'when', label: 'Date', width: '150px' },
    { key: 'doc', label: 'Document' },
    { key: 'total', label: 'Total', width: '110px', align: 'right' as const },
    { key: 'kra', label: 'KRA invoice', width: '170px' },
    { key: 'status', label: 'Status' },
    { key: 'action', label: '', width: '110px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      const res = await etimsApi.invoices(status, search.trim(), page, PER_PAGE);
      rows = res.data ?? [];
      total = res.meta?.total ?? 0;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load invoices');
    } finally {
      loading = false;
    }
  }

  async function retry(inv: EtimsInvoice) {
    retrying = inv.id;
    try {
      await etimsApi.retry(inv.id);
      toast.success('Queued — it is being sent to KRA now.');
      setTimeout(() => {
        void load();
        onchanged();
      }, 2500);
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Retry failed');
    } finally {
      retrying = 0;
    }
  }

  async function open(inv: EtimsInvoice) {
    try {
      detail = await etimsApi.invoice(inv.id);
      detailOpen = true;
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not load invoice');
    }
  }

  function pretty(raw?: string): string {
    if (!raw) return '';
    try {
      return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
      return raw;
    }
  }

  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  function onSearch() {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      page = 1;
      void load();
    }, 300);
  }

  $effect(() => {
    void status;
    void page;
    void load();
  });
</script>

<div class="filters">
  <Select bind:value={status} onchange={() => (page = 1)}>
    <option value="all">All invoices</option>
    <option value="pending">Waiting to send</option>
    <option value="rejected">Refused by KRA</option>
    <option value="review">Check on KRA portal</option>
    <option value="signed">Signed</option>
    <option value="cancelled">Not sent (voided)</option>
  </Select>
  <TextField bind:value={search} placeholder="Receipt or invoice no." oninput={onSearch} />
</div>

<DataTable {columns} {rows} rowKey={(r) => r.id} {loading} empty="No invoices here." onrowclick={open}>
  {#snippet cell(r: EtimsInvoice, col)}
    {#if col.key === 'when'}
      {formatDate(r.created_at)}
    {:else if col.key === 'doc'}
      <strong>{KIND_LABEL[r.kind]}</strong>
      <small>
        Receipt #{r.receipt_no} · {r.branch}{r.original_invoice_no
          ? ` · against KRA invoice ${r.original_invoice_no}`
          : ''}
      </small>
    {:else if col.key === 'total'}
      {formatMoney(r.total)}
    {:else if col.key === 'kra'}
      {#if r.cu_invoice_no}{r.cu_invoice_no}{:else if r.invoice_no}No. {r.invoice_no}{:else}<span class="dim">
          —
        </span>{/if}
    {:else if col.key === 'status'}
      <Badge tone={STATUS_TONE[r.status]}>{STATUS_LABEL[r.status]}</Badge>
      {#if r.last_error && r.status !== 'signed'}<small class="err" title={r.last_error}>
          {r.last_error}
        </small>{/if}
      {#if r.status === 'pending' && r.attempts > 0}<small>
          {r.attempts} attempt{r.attempts === 1 ? '' : 's'} · next {formatDate(r.next_attempt_at)}
        </small>{/if}
    {:else if col.key === 'action'}
      {#if canRetry && r.status === 'rejected'}
        <Button
          size="sm"
          variant="secondary"
          loading={retrying === r.id}
          onclick={(e) => {
            e.stopPropagation();
            void retry(r);
          }}
        >
          Resend
        </Button>
      {/if}
    {/if}
  {/snippet}
</DataTable>
<Pager {page} perPage={PER_PAGE} {total} onpage={(p) => (page = p)} />

<Modal
  bind:open={detailOpen}
  title={detail ? `${KIND_LABEL[detail.kind]} — receipt #${detail.receipt_no}` : ''}
  size="lg"
>
  {#if detail}
    <dl class="meta">
      <dt>Status</dt>
      <dd><Badge tone={STATUS_TONE[detail.status]}>{STATUS_LABEL[detail.status]}</Badge></dd>
      <dt>Trader invoice no.</dt>
      <dd>{detail.trader_invoice_no}</dd>
      <dt>KRA invoice no.</dt>
      <dd>{detail.invoice_no ?? '—'}</dd>
      {#if detail.cu_invoice_no}<dt>CU invoice no.</dt>
        <dd>{detail.cu_invoice_no}</dd>{/if}
      {#if detail.signature}<dt>Signature</dt>
        <dd>{detail.signature}</dd>{/if}
      {#if detail.signed_at}<dt>Signed</dt>
        <dd>{formatDate(detail.signed_at)}</dd>{/if}
      <dt>Attempts</dt>
      <dd>{detail.attempts}</dd>
      {#if detail.result_code}<dt>KRA result</dt>
        <dd>{detail.result_code}</dd>{/if}
      {#if detail.last_error}<dt>Last error</dt>
        <dd class="err">{detail.last_error}</dd>{/if}
    </dl>
    {#if detail.status === 'review'}
      <p class="note">
        KRA already holds this invoice number but the answer with its signature was lost. Look the invoice up
        on the KRA eTIMS portal to confirm it; the sale itself is fine.
      </p>
    {/if}
    {#if detail.request}<h4>Sent to KRA</h4>
      <pre>{pretty(detail.request)}</pre>{/if}
    {#if detail.response}<h4>KRA answer</h4>
      <pre>{pretty(detail.response)}</pre>{/if}
  {/if}
</Modal>

<style>
  .filters {
    display: flex;
    gap: var(--space-2);
    align-items: flex-end;
    margin-bottom: var(--space-3);
    flex-wrap: wrap;
  }
  small {
    display: block;
    color: var(--color-text-muted);
  }
  .err {
    color: var(--color-danger, #c0392b);
    max-width: 420px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dim {
    color: var(--color-text-muted);
  }
  .meta {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 4px var(--space-3);
    font-size: var(--text-sm);
  }
  .meta dt {
    color: var(--color-text-muted);
  }
  .meta dd {
    margin: 0;
    word-break: break-all;
  }
  .meta dd.err {
    white-space: normal;
  }
  .note {
    padding: var(--space-2) var(--space-3);
    background: var(--color-warning-soft, #fff6e5);
    border-radius: 6px;
    font-size: var(--text-sm);
  }
  pre {
    max-height: 260px;
    overflow: auto;
    background: var(--color-surface-muted, #f5f6f8);
    padding: var(--space-2);
    border-radius: 6px;
    font-size: 0.75rem;
  }
</style>
