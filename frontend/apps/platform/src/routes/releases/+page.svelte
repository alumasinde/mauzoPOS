<script lang="ts">
  // POS app releases: publish a till build per channel; tills see an update
  // notice on their next heartbeat. "Minimum supported" makes older tills
  // show the update as required.
  import { onMount } from 'svelte';
  import { ApiError } from '@mauzo/api-client';
  import { Badge, Button, DataTable, Modal, TextField, toast } from '@mauzo/ui';
  import { formatDate } from '@mauzo/utils';
  import { api } from '#lib/api.ts';
  import { auth } from '#lib/auth.svelte.ts';

  interface Release {
    id: number;
    version: string;
    channel: 'stable' | 'beta';
    download_url: string;
    sha256: string;
    notes: string | null;
    min_supported: string | null;
    status: 'published' | 'withdrawn';
    created_at: string;
  }

  let rows = $state<Release[]>([]);
  let loading = $state(true);
  let open = $state(false);
  let saving = $state(false);
  let form = $state({
    version: '',
    channel: 'stable',
    download_url: '',
    sha256: '',
    notes: '',
    min_supported: '',
  });

  const canManage = $derived(auth.can('platform.appversion.manage'));
  const columns = [
    { key: 'version', label: 'Version', width: '140px' },
    { key: 'channel', label: 'Channel', width: '100px' },
    { key: 'min', label: 'Min. supported', width: '130px' },
    { key: 'notes', label: 'Notes' },
    { key: 'when', label: 'Published', width: '150px' },
    { key: 'action', label: '', width: '110px', align: 'right' as const },
  ];

  async function load() {
    loading = true;
    try {
      rows = (await api.get<Release[]>('/api/v1/platform/app-releases')) ?? [];
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Failed to load releases');
    } finally {
      loading = false;
    }
  }

  async function publish() {
    saving = true;
    try {
      await api.post('/api/v1/platform/app-releases', form);
      toast.success(`v${form.version} published — tills see it within a minute.`);
      open = false;
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Publish failed');
    } finally {
      saving = false;
    }
  }

  async function withdraw(r: Release) {
    if (!confirm(`Withdraw v${r.version}? Tills stop being offered it.`)) return;
    try {
      await api.post(`/api/v1/platform/app-releases/${r.id}/withdraw`);
      toast.success('Withdrawn.');
      await load();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not withdraw');
    }
  }

  onMount(load);
</script>

<header class="head">
  <div>
    <h1>POS releases</h1>
    <p class="sub">
      Tills check on every heartbeat. Upload the signed installer to your download host first, then publish
      its https link and SHA-256 here.
    </p>
  </div>
  {#if canManage}
    <Button
      onclick={() => {
        form = { version: '', channel: 'stable', download_url: '', sha256: '', notes: '', min_supported: '' };
        open = true;
      }}
    >
      Publish release
    </Button>
  {/if}
</header>

<DataTable {columns} {rows} rowKey={(r) => r.id} {loading} empty="No releases published yet.">
  {#snippet cell(r: Release, col)}
    {#if col.key === 'version'}
      <strong>v{r.version}</strong>
      {#if r.status === 'withdrawn'}<Badge tone="danger">withdrawn</Badge>{/if}
    {:else if col.key === 'channel'}
      <Badge tone={r.channel === 'beta' ? 'warning' : 'info'}>{r.channel}</Badge>
    {:else if col.key === 'min'}
      {r.min_supported ? `v${r.min_supported}` : '—'}
    {:else if col.key === 'notes'}
      <span class="notes">{r.notes ?? ''}</span>
      <small title={r.sha256}>{r.download_url}</small>
    {:else if col.key === 'when'}
      {formatDate(r.created_at)}
    {:else if col.key === 'action'}
      {#if canManage && r.status === 'published'}
        <Button size="sm" variant="ghost" onclick={() => withdraw(r)}>Withdraw</Button>
      {/if}
    {/if}
  {/snippet}
</DataTable>

<Modal bind:open title="Publish a POS release" locked={saving}>
  <div class="grid">
    <TextField label="Version *" bind:value={form.version} placeholder="1.4.0" />
    <label class="field">
      <span>Channel</span>
      <select bind:value={form.channel}>
        <option value="stable">Stable (every till)</option>
        <option value="beta">Beta (pilot tills: MAUZO_UPDATE_CHANNEL=beta)</option>
      </select>
    </label>
    <TextField
      label="Installer link (https) *"
      bind:value={form.download_url}
      placeholder="https://…/MauzoPOS-1.4.0.exe"
    />
    <TextField label="SHA-256" bind:value={form.sha256} placeholder="64 hex characters" />
    <TextField
      label="Minimum supported version"
      bind:value={form.min_supported}
      placeholder="blank = none"
      hint="Tills below this show the update as required."
    />
    <TextField label="Notes" bind:value={form.notes} placeholder="What changed" />
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (open = false)} disabled={saving}>Cancel</Button>
    <Button onclick={publish} loading={saving}>Publish</Button>
  {/snippet}
</Modal>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 1rem;
    margin-bottom: 1.5rem;
  }
  h1 {
    margin: 0;
  }
  .sub {
    color: var(--color-text-muted);
    font-size: var(--text-sm);
    max-width: 640px;
  }
  small {
    display: block;
    color: var(--color-text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 420px;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--text-sm);
  }
  select {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: 6px;
    font: inherit;
  }
</style>
