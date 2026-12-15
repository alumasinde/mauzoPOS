<script lang="ts" module>
  import type { Product } from '@mauzo/types';

  /** The product request's eTIMS fields (KRA codes). */
  export interface EtimsAttrs {
    etims_item_class: string;
    etims_pkg_unit: string;
    etims_qty_unit: string;
    origin_country: string;
  }

  export function etimsOf(p: Product | null): EtimsAttrs {
    return {
      etims_item_class: p?.etims_item_class ?? '',
      etims_pkg_unit: p?.etims_pkg_unit ?? '',
      etims_qty_unit: p?.etims_qty_unit ?? '',
      origin_country: p?.origin_country ?? '',
    };
  }
</script>

<script lang="ts">
  // The product's KRA eTIMS attributes. Blank units fall back to KRA's
  // defaults (NT packaging; U pieces, or KG when sold by weight) and origin
  // to Kenya, so most shops only pick the item classification.
  import { TextField } from '@mauzo/ui';
  import ItemClassPicker from '#lib/etims/ItemClassPicker.svelte';

  interface Props {
    value: EtimsAttrs;
    weighted: boolean;
    errors: Record<string, string>;
    /** The picked classification's suggested tax type (A-E). */
    onclass?: (taxCode: string) => void;
  }
  let { value = $bindable(), weighted, errors, onclass }: Props = $props();
  // The server trims and upper-cases the codes.
</script>

<details class="etims" open={Object.values(value).some(Boolean)}>
  <summary>KRA eTIMS details</summary>
  <div class="grid">
    <ItemClassPicker
      bind:value={value.etims_item_class}
      error={errors.etims_item_class}
      onpick={(c) => {
        if (c.tax_code && /^[A-E]$/.test(c.tax_code)) onclass?.(c.tax_code);
      }}
    />
    <TextField
      label="Packaging unit"
      bind:value={value.etims_pkg_unit}
      placeholder="NT (net)"
      error={errors.etims_pkg_unit}
      hint="KRA code; blank = NT"
    />
    <TextField
      label="Quantity unit"
      bind:value={value.etims_qty_unit}
      placeholder={weighted ? 'KG' : 'U (pieces)'}
      error={errors.etims_qty_unit}
      hint="KRA code; blank = U, or KG when sold by weight"
    />
    <TextField
      label="Country of origin"
      bind:value={value.origin_country}
      placeholder="KE"
      maxlength={2}
      error={errors.origin_country}
    />
  </div>
</details>

<style>
  .etims {
    margin: 0.75rem 0;
    border: 1px solid var(--border, #d8dce3);
    border-radius: 8px;
    padding: 0.5rem 0.75rem;
  }
  .etims summary {
    cursor: pointer;
    font-weight: 600;
    font-size: 0.85rem;
    margin-bottom: 0.5rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 0.75rem;
  }
</style>
