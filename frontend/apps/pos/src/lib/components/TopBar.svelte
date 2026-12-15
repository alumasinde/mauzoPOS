<script lang="ts">
  import { Icon } from '@mauzo/ui';
  import { desktop } from '../desktop';
  import { formatDate, formatTime } from '@mauzo/utils';
  import type { Status, TerminalInfo, Session } from '../desktop';
  import { mpesafeed } from '../mpesafeed.svelte';
  import { pulse } from '../pulse.svelte';
  import SyncState from './SyncState.svelte';

  let {
    info,
    session,
    status,
    now,
    onsync,
    onmpesa,
    onsettings,
    onlock,
  }: {
    info: TerminalInfo | null;
    session: Session;
    status: Status | null;
    now: Date;
    onsync: () => void;
    onmpesa: () => void;
    onsettings: () => void;
    onlock: () => void;
  } = $props();

  const update = $derived(status?.update ?? null);
  function openUpdate() {
    void desktop()
      ?.OpenUpdate()
      .catch(() => {});
  }
</script>

<header class="topbar">
  <div class="brand">
    <span class="logo"><Icon name="cart" size={26} /></span>
    <div class="names">
      <strong>{info?.tenant ?? 'Mauzo POS'}</strong>
      <span class="tag">Sell smart.</span>
    </div>
  </div>
  <div class="meta">
    <span>Branch: <b>{info?.branch ?? '—'}</b></span>
    <span class="sep">|</span>
    <span>Till: <b>{info?.terminal ?? '—'}</b></span>
    <span class="sep">|</span>
    <span>Cashier: <b>{session.name}</b></span>
    <SyncState {status} {now} {onsync} />
    <span
      class="printer"
      class:warn={status?.printer !== 'ready'}
      title={status?.printer === 'ready' ? 'Printer ready' : 'No printer configured'}
    >
      <Icon name="printer" size={18} />
    </span>
    <button
      class="till-btn feed"
      onclick={onmpesa}
      title="M-Pesa payments — collections arriving at this till"
    >
      <Icon name="phone" size={17} />
      {#if mpesafeed.count > 0}<em class="feed-badge">{mpesafeed.count}</em>{/if}
    </button>
    <button
      class="till-btn"
      class:spin={pulse.syncing}
      disabled={pulse.syncing}
      onclick={onsync}
      title="Sync catalog & upload queued sales"
    >
      <Icon name="refresh" size={17} />
    </button>
  </div>
  <div class="right">
    {#if update}
      <button
        class="update"
        class:required={update.required}
        onclick={openUpdate}
        title={`${update.notes ? update.notes + ' — ' : ''}Download the installer, then close the till and run it.` +
          (update.sha256 ? ` SHA-256 ${update.sha256}` : '')}
      >
        <Icon name="download" size={15} />
        {update.required ? 'Update required' : 'Update'} v{update.version}
      </button>
    {/if}
    <span class="clock"><Icon name="clock" size={15} /> {formatDate(now)} {formatTime(now)}</span>
    <button class="icon" onclick={onsettings} title="Terminal settings"><Icon name="cog" size={20} /></button>
    <button class="icon" onclick={onlock} title="Lock (switch cashier)">
      <Icon name="lock" size={20} />
    </button>
  </div>
</header>

<style>
  .update {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid rgb(255 255 255 / 35%);
    background: rgb(255 255 255 / 12%);
    color: inherit;
    font: inherit;
    font-size: 0.8rem;
    font-weight: 600;
    cursor: pointer;
  }
  .update.required {
    background: var(--color-danger, #c0392b);
    border-color: transparent;
  }
  .topbar {
    display: flex;
    align-items: center;
    gap: var(--space-5);
    padding: var(--space-2) var(--space-4);
    background: var(--color-header);
    color: var(--color-header-text);
    height: 56px;
    flex-shrink: 0;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }
  .logo {
    display: inline-flex;
    color: var(--color-primary);
    background: var(--color-surface);
    border-radius: var(--radius-sm);
    padding: 4px;
  }
  .names {
    display: flex;
    flex-direction: column;
    line-height: 1.1;
  }
  .names strong {
    font-size: var(--text-lg);
  }
  .tag {
    font-size: var(--text-xs);
    opacity: 0.65;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    flex: 1;
    font-size: var(--text-sm);
  }
  .sep {
    opacity: 0.4;
  }
  .printer {
    display: inline-flex;
    opacity: 0.9;
  }
  .printer.warn {
    opacity: 0.45;
  }
  .till-btn {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    border: none;
    border-radius: var(--radius-sm);
    background: rgb(255 255 255 / 0.08);
    color: inherit;
    cursor: pointer;
    opacity: 0.9;
  }
  .till-btn:hover {
    opacity: 1;
    background: rgb(255 255 255 / 0.16);
  }
  .till-btn:disabled {
    cursor: default;
  }
  .till-btn.feed {
    color: #5ee08a;
  }
  .feed-badge {
    position: absolute;
    top: -5px;
    right: -6px;
    min-width: 15px;
    padding: 0 4px;
    border-radius: 999px;
    background: #00a651;
    color: #fff;
    font-size: 0.62rem;
    font-style: normal;
    font-weight: 700;
    line-height: 15px;
    text-align: center;
  }
  .till-btn.spin :global(svg) {
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .right {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    font-size: var(--text-sm);
  }
  .clock {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .icon {
    background: none;
    border: none;
    color: inherit;
    font-size: 1.2rem;
    cursor: pointer;
    opacity: 0.85;
  }
  .icon:hover {
    opacity: 1;
  }
</style>
