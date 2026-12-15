<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import type { SettingEntry } from '@mauzo/types';
  import { Button, DataTable, Modal, Select, TextField, toast, PageHeader } from '@mauzo/ui';
  import { api } from '#lib/api.ts';

  let rows = $state<SettingEntry[]>([]);
  let loading = $state(true);

  let open = $state(false);
  let editKey = $state('');
  let editValue = $state('');
  let saving = $state(false);
  let formError = $state<string | null>(null);

  // Typed editor state - the modal renders proper inputs per schema instead
  // of a raw JSON box for the common shapes.
  type Kind = 'bool' | 'enum' | 'multi' | 'csv' | 'text' | 'num' | 'json';
  let kind = $state<Kind>('json');
  let boolVal = $state(false);
  let enumOpts = $state<unknown[]>([]);
  let enumIdx = $state('0');
  let multiOpts = $state<string[]>([]);
  let multiVal = $state<Set<string>>(new Set());
  let textVal = $state('');
  let numVal = $state('');
  let maxLen = $state(0);

  const enumLabels: Record<string, string> = {
    cash: 'Cash',
    card: 'Card',
    mpesa: 'M-Pesa',
    bank: 'Bank',
    credit: 'Customer credit',
    loyalty: 'Loyalty points',
  };
  const optLabel = (v: unknown) => enumLabels[String(v)] ?? String(v);

  const columns = [
    { key: 'key', label: 'Key' },
    { key: 'value', label: 'Value' },
    { key: 'updated_at', label: 'Updated', width: '170px' },
    { key: 'actions', label: '', width: '80px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      rows = ((await api.get<SettingEntry[]>('/api/v1/t/settings')) ?? []).sort((a, b) =>
        a.key.localeCompare(b.key),
      );
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load settings');
    } finally {
      loading = false;
    }
  }

  function openEdit(e: SettingEntry) {
    editKey = e.key;
    formError = null;
    const sch = e.schema;
    editValue = JSON.stringify(e.value, null, 2);
    maxLen = sch?.maxLength ?? 0;
    if (sch?.type === 'boolean') {
      kind = 'bool';
      boolVal = e.value === true;
    } else if (Array.isArray(sch?.enum)) {
      kind = 'enum';
      enumOpts = sch?.enum ?? [];
      const i = enumOpts.findIndex((v) => v === e.value);
      enumIdx = String(i < 0 ? 0 : i);
    } else if (sch?.type === 'array' && Array.isArray(sch.items?.enum)) {
      kind = 'multi';
      multiOpts = (sch.items?.enum ?? []).map(String);
      multiVal = new Set(Array.isArray(e.value) ? (e.value as string[]).map(String) : []);
    } else if (sch?.type === 'array' && sch.items?.type === 'string') {
      kind = 'csv';
      textVal = Array.isArray(e.value) ? (e.value as string[]).join(', ') : '';
    } else if (sch?.type === 'string') {
      kind = 'text';
      textVal = typeof e.value === 'string' ? e.value : '';
    } else if (sch?.type === 'integer' || sch?.type === 'number') {
      kind = 'num';
      numVal = String(e.value ?? '');
    } else {
      kind = 'json';
    }
    open = true;
  }

  async function save() {
    saving = true;
    formError = null;
    try {
      let value: unknown;
      if (kind === 'bool') value = boolVal;
      else if (kind === 'enum') value = enumOpts[Number(enumIdx)];
      else if (kind === 'multi') value = [...multiVal];
      else if (kind === 'csv')
        value = textVal
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean);
      else if (kind === 'text') value = textVal;
      else if (kind === 'num') {
        const n = Number(numVal);
        if (numVal === '' || !Number.isFinite(n)) {
          formError = 'Enter a number';
          return;
        }
        value = n;
      } else {
        try {
          value = JSON.parse(editValue);
        } catch {
          formError = 'Value must be valid JSON (e.g. true, "text", 16, ["a","b"])';
          return;
        }
      }
      await api.put(`/api/v1/t/settings/${editKey}`, { value });
      toast.success('Setting saved');
      open = false;
      load();
    } catch (e) {
      formError = e instanceof ApiError ? e.message : 'Save failed';
    } finally {
      saving = false;
    }
  }

  function fmt(e: SettingEntry) {
    if (typeof e.value === 'boolean') return e.value ? 'On' : 'Off';
    if (Array.isArray(e.value)) return e.value.map(String).join(', ') || '-';
    const s = JSON.stringify(e.value);
    return s.length > 80 ? s.slice(0, 80) + '…' : s;
  }

  onMount(load);
</script>

<div class="page">
  <PageHeader title="Settings" sub="Business preferences, tax and receipt options." icon="cog" />
  <DataTable
    {columns}
    {rows}
    rowKey={(e) => e.key}
    {loading}
    empty="No settings yet - run onboarding to apply profile defaults."
  >
    {#snippet cell(e: SettingEntry, col)}
      {#if col.key === 'key'}
        <code>{e.key}</code>
      {:else if col.key === 'value'}
        <span class="muted"><code>{fmt(e)}</code></span>
      {:else if col.key === 'updated_at'}
        <span class="muted">{new Date(e.updated_at).toLocaleString()}</span>
      {:else if col.key === 'actions'}
        <Button size="sm" variant="secondary" onclick={() => openEdit(e)}>Edit</Button>
      {/if}
    {/snippet}
  </DataTable>
</div>

<Modal bind:open title="Edit setting" locked={saving}>
  <form
    class="form"
    onsubmit={(e) => {
      e.preventDefault();
      save();
    }}
  >
    {#if formError}<p class="error">{formError}</p>{/if}
    <p class="muted"><code>{editKey}</code></p>
    {#if kind === 'bool'}
      <label class="check">
        <input type="checkbox" bind:checked={boolVal} /> Enabled
      </label>
    {:else if kind === 'enum'}
      <label class="field">
        <span>Value</span>
        <Select bind:value={enumIdx}>
          {#each enumOpts as o, i (i)}<option value={String(i)}>{optLabel(o)}</option>{/each}
        </Select>
      </label>
    {:else if kind === 'multi'}
      <fieldset class="field">
        <span>Allowed values</span>
        {#each multiOpts as o (o)}
          <label class="check">
            <input
              type="checkbox"
              checked={multiVal.has(o)}
              onchange={(ev) => {
                const s = new Set(multiVal);
                if (ev.currentTarget.checked) s.add(o);
                else s.delete(o);
                multiVal = s;
              }}
            />
            {optLabel(o)}
          </label>
        {/each}
      </fieldset>
    {:else if kind === 'text'}
      <TextField label="Value" bind:value={textVal} maxlength={maxLen || undefined} />
    {:else if kind === 'num'}
      <TextField label="Value" bind:value={numVal} inputmode="decimal" />
    {:else if kind === 'csv'}
      <TextField label="Values, comma separated" bind:value={textVal} />
    {:else}
      <label class="field">
        <span>Value (JSON)</span>
        <textarea rows="5" bind:value={editValue}></textarea>
      </label>
    {/if}
  </form>
  {#snippet footer()}
    <Button variant="secondary" onclick={() => (open = false)}>Cancel</Button>
    <Button loading={saving} onclick={save}>Save</Button>
  {/snippet}
</Modal>

<style>
  .page {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .muted {
    color: var(--muted, #6b7280);
    font-size: 0.85rem;
    margin: 0;
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.9rem;
    border: none;
    padding: 0;
    margin: 0;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
  }
  .field textarea {
    padding: 0.5rem 0.6rem;
    border: 1px solid var(--border, #d1d5db);
    border-radius: 6px;
    font: inherit;
    font-family: monospace;
    background: var(--surface, #fff);
    color: inherit;
  }
  .error {
    color: var(--danger, #dc2626);
    margin: 0;
    font-size: 0.9rem;
  }
</style>
