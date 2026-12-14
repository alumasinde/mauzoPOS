<script lang="ts">
  // Top-bar notifications bell: a derived feed of things needing attention
  // (low stock, expiring batches, unallocated M-Pesa, pending variance reviews,
  // overdue supplier invoices). Polls while the app is open.
  import { onDestroy, onMount } from 'svelte';
  import { Icon } from '@mauzo/ui';
  import { notificationsApi, type AppNotification } from '#lib/notifications/api.ts';
  import { hrefFor } from '#lib/shell/routes.ts';
  import { onClickOutside } from './outside';

  const POLL_MS = 60_000;

  let open = $state(false);
  let items = $state<AppNotification[]>([]);
  let unread = $state(0);
  let timer: ReturnType<typeof setInterval> | undefined;

  async function load() {
    try {
      const f = await notificationsApi.feed();
      items = f.items ?? [];
      unread = f.unread;
    } catch {
      /* the bell is best-effort */
    }
  }

  function toggle() {
    open = !open;
    if (open) void load();
  }

  async function markRead(n: AppNotification) {
    if (n.read) return;
    n.read = true;
    unread = Math.max(0, unread - 1);
    try {
      await notificationsApi.read([n.key]);
    } catch {
      n.read = false;
      unread += 1;
    }
  }

  async function markAll() {
    try {
      await notificationsApi.readAll();
      items = items.map((n) => ({ ...n, read: true }));
      unread = 0;
    } catch {
      /* ignore */
    }
  }

  function goto(n: AppNotification) {
    void markRead(n);
    open = false;
  }

  function iconOf(n: AppNotification): string {
    switch (n.kind) {
      case 'low_stock':
      case 'expiry':
        return 'layers';
      case 'mpesa':
        return 'wallet';
      case 'shifts':
        return 'clock';
      default:
        return 'truck';
    }
  }

  onMount(() => {
    void load();
    timer = setInterval(() => void load(), POLL_MS);
  });
  onDestroy(() => clearInterval(timer));
</script>

<div class="bell" use:onClickOutside={() => (open = false)}>
  <button class="btn" aria-label="Notifications" aria-haspopup="menu" aria-expanded={open} onclick={toggle}>
    <Icon name="bell" size={20} />
    {#if unread > 0}<span class="count">{unread > 99 ? '99+' : unread}</span>{/if}
  </button>

  {#if open}
    <div class="panel" role="menu" aria-label="Notifications">
      <div class="head">
        <strong>Notifications</strong>
        {#if unread > 0}
          <button class="clear" onclick={markAll}>Mark all read</button>
        {/if}
      </div>
      {#if items.length === 0}
        <p class="empty">All clear, nothing needs attention.</p>
      {:else}
        <ul>
          {#each items as n (n.key)}
            <li class:read={n.read} class:warn={n.severity === 'warn'} class:danger={n.severity === 'danger'}>
              {#if n.link}
                <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- hrefFor() resolves it -->
                <a href={hrefFor(n.link)} onclick={() => goto(n)}>
                  <span class="ic"><Icon name={iconOf(n)} size={16} /></span>
                  <span class="txt"><strong>{n.title}</strong><small>{n.body}</small></span>
                </a>
              {:else}
                <button class="row" onclick={() => markRead(n)}>
                  <span class="ic"><Icon name={iconOf(n)} size={16} /></span>
                  <span class="txt"><strong>{n.title}</strong><small>{n.body}</small></span>
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>

<style>
  .bell {
    position: relative;
  }
  .btn {
    position: relative;
    display: grid;
    place-items: center;
    width: 38px;
    height: 38px;
    border: 1px solid transparent;
    border-radius: var(--radius-md);
    background: none;
    color: var(--color-text);
    cursor: pointer;
  }
  .btn:hover {
    border-color: var(--color-border);
  }
  .count {
    position: absolute;
    top: -4px;
    right: -6px;
    min-width: 18px;
    height: 18px;
    padding: 0 4px;
    border-radius: 9px;
    background: var(--color-danger);
    color: #fff;
    font-size: 10px;
    font-weight: 700;
    display: grid;
    place-items: center;
  }
  .panel {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    width: 340px;
    max-height: 420px;
    overflow-y: auto;
    background: var(--color-surface-raised);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-lg);
    z-index: 30;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: var(--space-2) var(--space-3);
    border-bottom: 1px solid var(--color-border);
    font-size: var(--text-sm);
  }
  .clear {
    background: none;
    border: 0;
    color: var(--color-primary);
    font: inherit;
    font-size: var(--text-xs);
    cursor: pointer;
  }
  .empty {
    padding: var(--space-4);
    margin: 0;
    color: var(--color-text-muted);
    font-size: var(--text-sm);
    text-align: center;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: var(--space-1);
  }
  li a,
  li .row {
    display: flex;
    gap: var(--space-2);
    width: 100%;
    padding: var(--space-2) var(--space-3);
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: var(--color-text);
    font: inherit;
    text-align: left;
    text-decoration: none;
    cursor: pointer;
  }
  li a:hover,
  li .row:hover {
    background: var(--color-surface-muted);
  }
  li.read {
    opacity: 0.55;
  }
  .ic {
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    flex-shrink: 0;
    border-radius: var(--radius-sm);
    background: var(--color-surface-muted);
    color: var(--color-text-muted);
  }
  li.warn .ic {
    color: var(--color-warning);
  }
  li.danger .ic {
    color: var(--color-danger);
  }
  .txt {
    display: flex;
    flex-direction: column;
    min-width: 0;
    font-size: var(--text-sm);
    line-height: 1.3;
  }
  .txt small {
    color: var(--color-text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
  }
</style>
