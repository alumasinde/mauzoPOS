<script lang="ts">
  import SaleList from '#lib/sales/SaleList.svelte';
  import { dayISO } from '@mauzo/utils';

  const monthStart = new Date();
  monthStart.setDate(1);
  const iso = dayISO;
</script>

<SaleList
  title="Sales history"
  subtitle="Browse past transactions - defaults to this month; widen the dates to go further back."
  defaultFrom={iso(monthStart)}
/>
