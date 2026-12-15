<script lang="ts">
  // KRA tax type picker (A-E) with today's rates; '' = a custom VAT rate
  // (legacy products, not eTIMS-ready).
  import { DEFAULT_TAX_TYPES, taxApi, taxTypeLabel, type TaxType } from './api.ts';

  let { value = $bindable(''), error }: { value: string; error?: string } = $props();

  type Row = Pick<TaxType, 'code' | 'label' | 'charges_vat' | 'current_rate'>;
  let types = $state<Row[]>(DEFAULT_TAX_TYPES);

  $effect(() => {
    taxApi
      .types()
      .then((t) => {
        if (t?.length) types = t;
      })
      .catch(() => {}); // statutory defaults stay
  });
</script>

<label class="field">
  <span>Tax type (KRA)</span>
  <select bind:value>
    {#each types as t (t.code)}<option value={t.code}>{taxTypeLabel(t)}</option>{/each}
    <option value="">Custom VAT rate (not eTIMS-ready)</option>
  </select>
  {#if error}<small class="err">{error}</small>{/if}
</label>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
  }
  .field span {
    font-weight: 500;
    color: var(--text-muted, #667);
  }
  select {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--border, #d8dce3);
    border-radius: 6px;
    font: inherit;
    background: var(--surface, #fff);
  }
  .err {
    color: var(--danger, #c0392b);
    font-size: 0.75rem;
  }
</style>
