<script lang="ts">
  // Tax types — the KRA classification every product carries, with the
  // VAT rate in force today and any change already scheduled.
  import { ApiError } from '@mauzo/api-client';
  import { Badge, PageHeader, toast } from '@mauzo/ui';
  import { formatDate } from '@mauzo/utils';
  import { taxApi, type TaxType } from '#lib/tax/api.ts';

  let types = $state<TaxType[]>([]);
  let loading = $state(true);

  const USE: Record<string, string> = {
    A: 'Unprocessed food, medicines, agricultural inputs and other items exempt under the VAT Act.',
    B: 'Most goods and services.',
    C: 'Exports and other zero-rated supplies: VAT at 0%, input VAT still claimable.',
    D: 'Sales outside VAT (non-registered business, or items not subject to VAT).',
    E: 'Items KRA taxes at the reduced rate (e.g. petroleum products).',
  };

  $effect(() => {
    taxApi
      .types()
      .then((t) => (types = t ?? []))
      .catch((e) => toast.error(e instanceof ApiError ? e.message : 'Could not load tax types'))
      .finally(() => (loading = false));
  });

  const today = new Date().toISOString().slice(0, 10);
  function scheduled(t: TaxType) {
    return t.history.filter((h) => h.effective_from.slice(0, 10) > today);
  }
</script>

<PageHeader
  title="Tax types"
  icon="percent"
  sub="Each product carries a KRA tax type. Prices include VAT; the rate comes from the type and changes on its effective date by itself."
/>

{#if loading}
  <p class="dim">Loading…</p>
{:else}
  <table class="types">
    <thead>
      <tr><th>Type</th><th>Name</th><th>Rate today</th><th>Use for</th><th>Scheduled change</th></tr>
    </thead>
    <tbody>
      {#each types as t (t.code)}
        <tr>
          <td><strong class="code">{t.code}</strong></td>
          <td>{t.label}</td>
          <td>
            {#if t.charges_vat}{Number(t.current_rate)}%{:else}<Badge>no VAT</Badge>{/if}
          </td>
          <td class="use">{USE[t.code] ?? ''}</td>
          <td>
            {#each scheduled(t) as h (h.id)}
              <div>{Number(h.rate)}% from {formatDate(h.effective_from)}{h.note ? ` — ${h.note}` : ''}</div>
            {:else}<span class="dim">—</span>{/each}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
  <p class="dim note">
    Statutory rates are maintained by the platform when the law changes. Past sales always keep the rate they
    were charged.
  </p>
{/if}

<style>
  .types {
    width: 100%;
    border-collapse: collapse;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: 8px;
    font-size: var(--text-sm);
  }
  th,
  td {
    text-align: left;
    padding: var(--space-2) var(--space-3);
    border-bottom: 1px solid var(--color-border);
    vertical-align: top;
  }
  th {
    color: var(--color-text-muted);
    font-weight: 600;
  }
  .code {
    font-size: 1.1rem;
  }
  .use {
    max-width: 420px;
    color: var(--color-text-muted);
  }
  .dim {
    color: var(--color-text-muted);
  }
  .note {
    margin-top: var(--space-3);
    font-size: var(--text-sm);
  }
</style>
