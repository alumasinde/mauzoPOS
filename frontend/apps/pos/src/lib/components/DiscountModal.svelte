<script lang="ts">
  // Line discount (F8). Amount or percent, quick percentages, and the
  // cashier's limit shown up front. A discount the cashier may not give on
  // their own asks for the supervisor PIN right here — never at payment.
  import { Icon } from '@mauzo/ui';
  import { access, APPROVE } from '../access.svelte';
  import { cart } from '../cart.svelte';
  import { desktop } from '../desktop';
  import { errMsg } from '../errors';
  import { formatMoney } from '../money';

  let { currency = 'KSh', onclose }: { currency?: string; onclose: () => void } = $props();

  const bridge = desktop();
  const index = cart.selected;
  const row = $derived(cart.rows[index]);
  // Undiscounted line value: unit price × qty.
  const gross = $derived(row?.priced ? Number(row.priced.unit_price) * row.qty : 0);
  const current = $derived(Number(row?.line_discount || 0));

  let mode = $state<'amount' | 'percent'>('percent');
  let value = $state('');
  let busy = $state(false);
  let error = $state('');
  let input = $state<HTMLInputElement | null>(null);

  const QUICK = [5, 10, 15, 20, 50];

  // The discount in money, rounded to the cent.
  const amount = $derived.by(() => {
    const n = Number(value);
    if (!value || !Number.isFinite(n) || n < 0) return 0;
    const raw = mode === 'percent' ? (gross * n) / 100 : n;
    return Math.round(raw * 100) / 100;
  });
  const pct = $derived(gross > 0 ? (amount / gross) * 100 : 0);
  const limit = access.maxDiscount;
  const mayDiscount = access.canAny('pos.discount.apply', 'pos.discount.override');
  const unlimited = access.can('pos.discount.override') || limit === null;
  const overLimit = $derived(!mayDiscount || (!unlimited && amount > 0 && pct > (limit ?? 0) + 1e-9));
  const tooBig = $derived(amount > gross + 1e-9);

  $effect(() => input?.focus());

  function quick(p: number) {
    mode = 'percent';
    value = String(p);
    void apply();
  }

  async function apply(clear = false) {
    if (!bridge || busy || !row) return;
    const amt = clear ? 0 : amount;
    if (!clear && (amt <= 0 || tooBig)) {
      error = tooBig ? 'The discount is more than the line is worth.' : 'Enter a discount.';
      return;
    }
    busy = true;
    error = '';
    try {
      const text = amt.toFixed(2);
      // The same rule the server applies at payment, checked now.
      const reason = clear ? '' : await bridge.SupervisorReason(cart.payloadWithDiscount(index, text));
      if (reason) {
        const grant = await access.approve({
          perm: APPROVE.sale,
          reason: `${reason}: ${currency} ${formatMoney(text)} off ${row.name}.`,
          title: 'Approve discount',
        });
        if (grant === null) return; // cancelled: the discount is not applied
        cart.grant = grant;
      }
      await cart.setDiscount(index, clear ? '0' : text);
      onclose();
    } catch (e) {
      error = errMsg(e, 'Could not apply the discount');
    } finally {
      busy = false;
    }
  }
</script>

<div class="modal" role="dialog" aria-modal="true" aria-labelledby="disc-title">
  <header>
    <h3 id="disc-title"><Icon name="percent" size={20} /> Discount</h3>
    <button class="x" onclick={onclose} aria-label="Close"><Icon name="x" size={20} /></button>
  </header>

  {#if row}
    <div class="line">
      <b>{row.name}</b>
      <span>
        {row.qty} × {formatMoney(row.priced?.unit_price ?? '0')} = {currency}
        {formatMoney(String(gross))}
      </span>
    </div>

    <div class="quick">
      {#each QUICK as p (p)}
        <button
          class:locked={!unlimited && (!mayDiscount || p > (limit ?? 0))}
          disabled={busy}
          onclick={() => quick(p)}
        >
          {p}%
          {#if !unlimited && (!mayDiscount || p > (limit ?? 0))}<Icon name="lock" size={12} />{/if}
        </button>
      {/each}
    </div>

    <div class="entry">
      <div class="seg" role="radiogroup" aria-label="Discount type">
        <button class:on={mode === 'percent'} onclick={() => (mode = 'percent')}>%</button>
        <button class:on={mode === 'amount'} onclick={() => (mode = 'amount')}>{currency}</button>
      </div>
      <input
        bind:this={input}
        bind:value
        inputmode="decimal"
        placeholder={mode === 'percent' ? 'e.g. 10' : 'e.g. 50'}
        onkeydown={(e) => e.key === 'Enter' && void apply()}
      />
    </div>

    <p class="calc">
      {#if amount > 0}
        {currency}
        {formatMoney(amount.toFixed(2))} off · {pct.toFixed(1)}% · line now
        {currency}
        {formatMoney(Math.max(0, gross - amount).toFixed(2))}
      {:else}
        &nbsp;
      {/if}
    </p>

    <p class="limit" class:warn={overLimit && amount > 0}>
      <Icon name={overLimit && amount > 0 ? 'lock' : 'info'} size={14} />
      {#if !mayDiscount}
        Your role cannot give discounts — a supervisor approves each one.
      {:else if unlimited}
        No discount limit for your role.
      {:else if overLimit && amount > 0}
        Above your {limit}% limit — a supervisor PIN is needed.
      {:else}
        Your limit: {limit}% of the line.
      {/if}
    </p>

    {#if error}<p class="err">{error}</p>{/if}

    <div class="row2">
      {#if current > 0}
        <button class="ghost" disabled={busy} onclick={() => void apply(true)}>Remove discount</button>
      {:else}
        <button class="ghost" disabled={busy} onclick={onclose}>Cancel</button>
      {/if}
      <button class="go" disabled={busy || amount <= 0 || tooBig} onclick={() => void apply()}>
        {#if busy}Applying…{:else if overLimit && amount > 0}<Icon name="lock" size={16} /> Approve & apply{:else}Apply{/if}
      </button>
    </div>
  {/if}
</div>

<style>
  .modal {
    width: min(460px, 94vw);
    background: var(--color-surface);
    border-radius: var(--radius-lg);
    padding: var(--space-5);
    box-shadow: 0 12px 40px rgb(0 0 0 / 0.3);
    display: grid;
    gap: var(--space-3);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin: 0;
  }
  .x {
    display: inline-flex;
    padding: 6px;
    border: 0;
    background: none;
    cursor: pointer;
    color: var(--color-text-muted);
  }
  .line {
    display: grid;
    gap: 2px;
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    background: var(--color-surface-muted);
  }
  .line span {
    font-size: var(--text-sm);
    color: var(--color-text-muted);
    font-variant-numeric: tabular-nums;
  }
  .quick {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: var(--space-2);
  }
  .quick button {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    height: 52px;
    font: inherit;
    font-size: 1.15rem;
    font-weight: 800;
    border: 1px solid color-mix(in srgb, var(--color-primary) 35%, transparent);
    border-radius: var(--radius-md);
    background: color-mix(in srgb, var(--color-primary) 8%, var(--color-surface));
    color: var(--color-primary);
    cursor: pointer;
  }
  .quick button.locked {
    color: var(--color-text-muted);
    border-color: var(--color-border);
    background: var(--color-surface-muted);
  }
  .quick button:active {
    transform: scale(0.97);
  }
  .entry {
    display: flex;
    gap: var(--space-2);
  }
  .seg {
    display: flex;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    overflow: hidden;
  }
  .seg button {
    min-width: 56px;
    font: inherit;
    font-weight: 700;
    border: 0;
    background: var(--color-surface);
    cursor: pointer;
  }
  .seg button.on {
    color: #fff;
    background: var(--color-primary);
  }
  input {
    flex: 1;
    min-width: 0;
    padding: var(--space-3);
    font: inherit;
    font-size: var(--text-2xl);
    text-align: center;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }
  .calc {
    margin: 0;
    min-height: 1.3em;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .limit {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-text-muted);
  }
  .limit.warn {
    color: var(--color-warning-text, #8a5a00);
    font-weight: 700;
  }
  .err {
    margin: 0;
    color: var(--color-danger);
    font-weight: 600;
  }
  .row2 {
    display: flex;
    gap: var(--space-2);
  }
  .go,
  .ghost {
    flex: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-height: 54px;
    font: inherit;
    font-weight: 700;
    border-radius: var(--radius-md);
    cursor: pointer;
  }
  .go {
    color: #fff;
    background: var(--color-primary);
    border: none;
  }
  .go:disabled,
  .ghost:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .ghost {
    background: none;
    border: 1px solid var(--color-border);
  }
</style>
