<script lang="ts">
  // Shared report filter bar: date window, branch picker and export buttons.
  import { Button, Icon, Select, toast } from '@mauzo/ui';
  import type { Branch } from '@mauzo/types';
  import { downloadExport, type ExportFormat, type ReportFilters } from '#lib/reports/api.ts';

  interface Props {
    branches: Branch[];
    from: string;
    until: string;
    branchId: string;
    /** Export name for /reports/export/{name}, empty hides the buttons. */
    exportName?: string;
    /** Extra params merged into the export query (group_by, report, days). */
    exportExtra?: ReportFilters;
  }
  let {
    branches,
    from = $bindable(),
    until = $bindable(),
    branchId = $bindable(),
    exportName = '',
    exportExtra = {},
  }: Props = $props();

  let exporting = $state(false);

  async function run(format: ExportFormat) {
    exporting = true;
    try {
      await downloadExport(exportName, { from, until, branch_id: branchId, ...exportExtra }, format);
    } catch {
      toast.error('Could not download the export');
    } finally {
      exporting = false;
    }
  }
</script>

<div class="bar">
  <label class="fld">
    <span>From</span>
    <input type="date" bind:value={from} />
  </label>
  <label class="fld">
    <span>Until</span>
    <input type="date" bind:value={until} />
  </label>
  <Select bind:value={branchId} aria-label="Branch">
    <option value="">All branches</option>
    {#each branches as b (b.id)}
      <option value={b.id}>{b.name}</option>
    {/each}
  </Select>
  {#if exportName}
    <span class="spacer"></span>
    <Button variant="ghost" size="sm" loading={exporting} onclick={() => run('csv')}>
      <Icon name="file" size={14} /> CSV
    </Button>
    <Button variant="ghost" size="sm" loading={exporting} onclick={() => run('xlsx')}>
      <Icon name="file" size={14} /> Excel
    </Button>
    <Button variant="ghost" size="sm" loading={exporting} onclick={() => run('pdf')}>
      <Icon name="file" size={14} /> PDF
    </Button>
  {/if}
</div>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: var(--text-xs);
    color: var(--color-text-muted);
  }
  .fld input {
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
  }
  .spacer {
    flex: 1;
  }
</style>
