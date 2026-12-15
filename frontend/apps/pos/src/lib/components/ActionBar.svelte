<script lang="ts">
  // Bottom action bar. Buttons follow the cashier's rights: an action the
  // role cannot do is greyed out - with a lock when a supervisor PIN can
  // approve it (the PIN is asked for when the action is used). A payment
  // method button opens the payment drawer on that method in one tap;
  // "Exact cash" (F9) completes a cash sale without opening the keypad.
  import { Icon } from '@mauzo/ui';
  import { onMount } from 'svelte';
  import { access } from '../access.svelte';
  import { cart } from '../cart.svelte';
  import { formatMoney } from '../money';
  import { METHOD_INFO, paymethods } from '../pay/methods.svelte';

  type Method = 'cash' | 'mpesa' | 'card' | 'bank' | 'credit' | 'loyalty';
  let {
    currency = 'KSh',
    method = $bindable<Method>('cash'),
    onaction,
  }: {
    currency?: string;
    method?: Method;
    onaction: (a: string) => void;
  } = $props();

  // Only the methods the shop has switched on; re-read after each sync.
  const methods = $derived(paymethods.list.map((key) => ({ key, ...METHOD_INFO[key] })));
  const empty = $derived(cart.count === 0);
  const hasCash = $derived(paymethods.list.includes('cash'));

  // Per-button state: off = cannot be used now; locked = needs a supervisor.
  const acts = $derived([
    {
      key: 'cancel',
      label: 'Cancel',
      icon: 'x',
      kbd: 'Esc',
      danger: true,
      off: empty,
      locked: !access.can('pos.sale.cancel'),
    },
    {
      key: 'hold',
      label: 'Hold / Recall',
      icon: 'pause',
      kbd: 'F5',
      off: !access.canAny('pos.sale.hold', 'pos.sale.recall'),
      locked: false,
    },
    { key: 'pricecheck', label: 'Price Check', icon: 'tag', kbd: 'F6', off: false, locked: false },
    { key: 'quantity', label: 'Quantity', icon: 'grid', kbd: 'F7', off: empty, locked: false },
    {
      key: 'discount',
      label: 'Discount',
      icon: 'percent',
      kbd: 'F8',
      off: empty,
      locked: !access.canAny('pos.discount.apply', 'pos.discount.override'),
    },
    { key: 'more', label: 'More', icon: 'dots', kbd: '▾', off: false, locked: false },
  ]);

  onMount(() => void paymethods.load());
  $effect(() => {
    if (!paymethods.list.includes(method)) method = paymethods.pick(method);
  });

  function payWith(m: Method) {
    method = m;
    onaction('pay');
  }
</script>

<footer class="bar">
  <div class="acts">
    {#each acts as a (a.key)}
      <button
        class="act"
        class:danger={a.danger}
        class:locked={a.locked}
        disabled={a.off}
        title={a.off ? '' : a.locked ? 'Needs a supervisor PIN' : ''}
        onclick={() => onaction(a.key)}
      >
        <span class="ic"><Icon name={a.icon} size={20} /></span>
        <span>{a.label}</span>
        <small>{a.kbd}</small>
        {#if a.locked && !a.off}<span class="lock"><Icon name="lock" size={12} /></span>{/if}
      </button>
    {/each}
  </div>

  <div class="pay">
    <div class="pmethods">
      {#each methods as m (m.key)}
        <button
          class="pm pm-{m.key}"
          disabled={empty}
          onclick={() => payWith(m.key)}
          title="Pay by {m.label}"
        >
          <span class="pi"><Icon name={m.icon} size={20} /></span>{m.label}
        </button>
      {/each}
    </div>
    {#if hasCash}
      <button
        class="exact"
        disabled={empty}
        onclick={() => onaction('exact')}
        title="Customer pays the exact amount in cash"
      >
        Exact cash
        <small>F9</small>
      </button>
    {/if}
    <button class="paynow" disabled={empty} onclick={() => onaction('pay')}>
      <span class="ck"><Icon name="check" size={22} /></span>
      Pay {currency}
      {formatMoney(cart.totals.total)}
      <small>F10</small>
    </button>
  </div>
</footer>

<style>
  .bar {
    display: flex;
    gap: var(--space-3);
    align-items: stretch;
    padding: var(--space-2) var(--space-3);
    background: var(--color-surface);
    border-top: 1px solid var(--color-border);
    flex-shrink: 0;
  }
  .acts {
    display: flex;
    gap: var(--space-2);
  }
  button {
    touch-action: manipulation; /* no double-tap zoom delay on touch screens */
    -webkit-tap-highlight-color: transparent;
    transition:
      transform 60ms ease-out,
      background-color 80ms;
  }
  button:not(:disabled):active {
    transform: scale(0.96);
  }
  .act {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-width: 88px;
    padding: var(--space-2) var(--space-3);
    border: none;
    border-radius: var(--radius-md);
    cursor: pointer;
    background: var(--color-primary);
    color: #fff;
    font-size: var(--text-sm);
    font-weight: 600;
    gap: 1px;
  }
  .act:hover:not(:disabled) {
    background: var(--color-primary-hover);
  }
  .act.danger {
    background: var(--color-danger);
  }
  .act.danger:hover:not(:disabled) {
    background: var(--color-danger-hover);
  }
  /* Needs a supervisor: muted, still usable (the PIN is asked for). */
  .act.locked,
  .act.locked:hover:not(:disabled) {
    color: var(--color-text);
    background: var(--color-surface-muted);
    box-shadow: inset 0 0 0 1px var(--color-border);
  }
  /* Not possible right now (empty cart, or the role cannot do it at all). */
  .act:disabled {
    color: var(--color-text-muted);
    background: var(--color-surface-muted);
    cursor: default;
    opacity: 0.6;
  }
  .lock {
    position: absolute;
    top: 4px;
    right: 6px;
    display: inline-flex;
    color: var(--color-warning-text, #8a5a00);
  }
  .ic,
  .pi,
  .ck {
    display: inline-flex;
  }
  .act small {
    font-size: 0.65rem;
    opacity: 0.75;
  }
  .pay {
    display: flex;
    align-items: stretch;
    gap: var(--space-2);
    margin-left: auto;
  }
  .pmethods {
    display: flex;
    gap: var(--space-2);
  }
  .pm {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 1px;
    min-width: 72px;
    padding: var(--space-2);
    border: none;
    border-radius: var(--radius-md);
    background: #2f5fb3;
    color: #fff;
    font-weight: 600;
    font-size: var(--text-sm);
    cursor: pointer;
  }
  .pm-cash {
    background: var(--color-success);
  }
  .pm-mpesa {
    background: #00a651; /* Safaricom green */
  }
  .pm-card,
  .pm-bank {
    background: #2f5fb3;
  }
  .pm-credit {
    background: #5a6270;
  }
  .pm:disabled,
  .exact:disabled,
  .paynow:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .exact {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-width: 96px;
    padding: var(--space-2) var(--space-3);
    border: 2px solid var(--color-success);
    border-radius: var(--radius-md);
    background: color-mix(in srgb, var(--color-success) 10%, var(--color-surface));
    color: var(--color-success);
    font: inherit;
    font-weight: 800;
    cursor: pointer;
  }
  .exact small {
    font-size: 0.65rem;
    font-weight: 600;
    opacity: 0.8;
  }
  .paynow {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-width: 170px;
    padding: var(--space-2) var(--space-4);
    background: var(--color-success);
    color: #fff;
    border: none;
    border-radius: var(--radius-md);
    font-size: var(--text-lg);
    font-weight: 800;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
  }
  .paynow:hover:not(:disabled) {
    background: var(--color-success-hover);
  }
  @media (max-width: 1180px) {
    .act {
      min-width: 72px;
      padding: var(--space-2);
    }
    .pm {
      min-width: 60px;
    }
    .exact {
      min-width: 80px;
    }
    .paynow {
      min-width: 140px;
      font-size: var(--text-md, 1rem);
    }
  }
  .paynow small {
    font-size: 0.7rem;
    font-weight: 500;
    opacity: 0.8;
  }
</style>
