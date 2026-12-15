<script lang="ts">
  // A branch's eTIMS device identity: the KRA PIN, the branch id KRA gave
  // the branch (00 = head office) and the OSCU serial from the eTIMS portal.
  import { Button, Modal, TextField, toast } from '@mauzo/ui';
  import { ApiError } from '@mauzo/api-client';
  import { etimsApi, type DeviceConfig, type EtimsDevice } from './api.ts';

  interface Props {
    open: boolean;
    device: EtimsDevice | null;
    onsaved: (d: EtimsDevice) => void;
  }
  let { open = $bindable(), device, onsaved }: Props = $props();

  let environment = $state<DeviceConfig['environment']>('sandbox');
  let tin = $state('');
  let bhf = $state('00');
  let serial = $state('');
  let manual = $state(false);
  let cmcKey = $state('');
  let cuId = $state('');
  let saving = $state(false);
  let errors = $state<Record<string, string>>({});

  $effect(() => {
    if (!open || !device) return;
    environment = device.environment || 'sandbox';
    tin = device.tin;
    bhf = device.bhf_id || '00';
    serial = device.device_serial;
    manual = false;
    cmcKey = '';
    cuId = '';
    errors = {};
  });

  async function save() {
    if (!device) return;
    saving = true;
    errors = {};
    try {
      const body: DeviceConfig = {
        environment,
        tin: tin.trim().toUpperCase(),
        bhf_id: bhf.trim(),
        device_serial: serial.trim(),
      };
      if (manual) {
        body.cmc_key = cmcKey.trim();
        body.cu_id = cuId.trim();
      }
      const d = await etimsApi.configure(device.branch_id, body);
      toast.success('Device details saved.');
      open = false;
      onsaved(d);
    } catch (e) {
      if (e instanceof ApiError && e.details) errors = e.details as Record<string, string>;
      toast.error(e instanceof ApiError ? e.message : 'Could not save');
    } finally {
      saving = false;
    }
  }
</script>

<Modal bind:open title={`eTIMS device — ${device?.branch_name ?? ''}`} locked={saving}>
  <p class="intro">
    Register an <strong>OSCU</strong> device for this branch on the KRA eTIMS portal first, then enter the
    details KRA shows there. Use <strong>Sandbox</strong> until KRA certifies your integration.
  </p>
  <div class="grid">
    <label class="field">
      <span>Environment</span>
      <select bind:value={environment}>
        <option value="sandbox">Sandbox (testing)</option>
        <option value="production">Production (live)</option>
      </select>
    </label>
    <TextField
      label="KRA PIN *"
      bind:value={tin}
      placeholder="P051234567X"
      error={errors.tin}
      maxlength={11}
    />
    <TextField
      label="KRA branch ID *"
      bind:value={bhf}
      placeholder="00"
      hint="00 = head office"
      error={errors.bhf_id}
      maxlength={2}
    />
    <TextField label="Device serial number *" bind:value={serial} error={errors.device_serial} />
  </div>
  <label class="check">
    <input type="checkbox" bind:checked={manual} />
    This device was already initialised elsewhere (KRA answers “device installed” and does not send the key again)
  </label>
  {#if manual}
    <div class="grid">
      <TextField
        label="Communication key (cmcKey)"
        bind:value={cmcKey}
        error={errors.cmc_key}
        type="password"
      />
      <TextField label="CU / SDC ID" bind:value={cuId} error={errors.cu_id} />
    </div>
  {/if}
  {#if device?.configured && device.last_invoice_no > 0}
    <p class="warn">
      This device has already sent invoices: its PIN, branch ID and serial can no longer change (KRA numbers
      invoices per device). Register a new device instead.
    </p>
  {/if}
  {#snippet footer()}
    <Button variant="ghost" onclick={() => (open = false)} disabled={saving}>Cancel</Button>
    <Button onclick={save} loading={saving}>Save</Button>
  {/snippet}
</Modal>

<style>
  .intro {
    margin: 0 0 var(--space-3);
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: var(--space-3);
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--text-sm);
  }
  .field span {
    font-weight: 500;
    color: var(--color-text-muted);
  }
  select {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--color-border);
    border-radius: 6px;
    font: inherit;
    background: var(--color-surface);
  }
  .check {
    display: flex;
    gap: var(--space-2);
    align-items: flex-start;
    margin: var(--space-3) 0;
    font-size: var(--text-sm);
  }
  .warn {
    margin-top: var(--space-3);
    padding: var(--space-2) var(--space-3);
    border-radius: 6px;
    background: var(--color-warning-soft, #fff6e5);
    font-size: var(--text-sm);
  }
</style>
