<script lang="ts">
  // Checkout modals (price check, quantity, discount, more, unknown barcode);
  // open() also routes to the pay and held components. The supervisor PIN is
  // SupervisorPrompt (access.approve), mounted once in App.
  import { type PayResult } from '../desktop';
  import { cart } from '../cart.svelte';
  import { access } from '../access.svelte';
  import PayModal from './PayModal.svelte';
  import HeldModal from './HeldModal.svelte';
  import ValuePrompt from './ValuePrompt.svelte';
  import MoreModal from './MoreModal.svelte';
  import LookupModal from './LookupModal.svelte';
  import MpesaFeedModal from './MpesaFeedModal.svelte';
  import ShiftFlow from './ShiftFlow.svelte';
  import UnknownBarcode from './UnknownBarcode.svelte';
  import PriceCheck from './PriceCheck.svelte';
  import DiscountModal from './DiscountModal.svelte';

  type Modal =
    | 'none'
    | 'pricecheck'
    | 'quantity'
    | 'discount'
    | 'held'
    | 'pay'
    | 'more'
    | 'unknown'
    | 'lookup'
    | 'mpesa'
    | 'shiftopen'
    | 'shiftcash'
    | 'shiftclose'
    | 'shiftreport';

  let {
    currency = 'KSh',
    method = 'cash',
    onpaid,
    onhold,
    onlock,
    onsync,
    onswitch,
  }: {
    currency?: string;
    method?: string;
    onpaid: (r: PayResult) => void;
    onhold: (label: string) => void;
    onlock: () => void;
    onsync: () => void;
    onswitch: () => void;
  } = $props();

  let which = $state<Modal>('none');
  // The pay modal's method defaults to the action bar's; a feed pick forces mpesa.
  let payMethod = $state('');

  // price check
  let pcCode = $state('');

  // quantity
  let qtyValue = $state('');

  // unknown barcode
  let unknownCode = $state('');

  // "Exact cash" (F9): the pay drawer takes the exact amount in cash and
  // completes at once.
  let payExact = $state(false);

  export function open(m: Modal, code = '') {
    if (m === 'pay') payMethod = '';
    payExact = false;
    which = m;
    if (m === 'pricecheck') pcCode = code;
    if (m === 'quantity') qtyValue = String(cart.rows[cart.selected]?.qty ?? 1);
    if (m === 'unknown') unknownCode = code;
  }

  /** Pays the whole cart in exact cash in one step. */
  export function payExactCash() {
    open('pay');
    payMethod = 'cash';
    payExact = true;
  }

  // Esc closes the small dialogs (pay and held handle their own keys).
  function onkey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || access.pending) return;
    if (which === 'none' || which === 'pay' || which === 'held') return;
    e.preventDefault();
    close();
  }

  /** A modal is showing - checkout shortcuts (Esc = cancel sale) must not fire. */
  export function isOpen(): boolean {
    return which !== 'none';
  }

  export function close() {
    which = 'none';
  }

  // A completed sale closes the drawer; the result shows in the empty cart.
  function paid(r: PayResult) {
    close();
    onpaid(r);
  }

  async function applyQty() {
    const n = Number(qtyValue);
    if (n > 0) await cart.setQty(cart.selected, n);
    close();
  }
</script>

<svelte:window onkeydown={onkey} />

{#if which === 'pay'}
  <PayModal {currency} method={payMethod || method} exact={payExact} onclose={close} onpaid={paid} />
{:else if which === 'mpesa'}
  <div class="overlay" role="presentation" onclick={(e) => e.target === e.currentTarget && close()}>
    <MpesaFeedModal
      onclose={close}
      onuse={() => {
        payMethod = 'mpesa';
        which = 'pay';
      }}
    />
  </div>
{:else if which === 'held'}
  <HeldModal onclose={close} {onhold} />
{:else if which === 'lookup'}
  <div class="overlay" role="presentation" onclick={(e) => e.target === e.currentTarget && close()}>
    <LookupModal {currency} onclose={close} />
  </div>
{:else if which !== 'none'}
  <div class="overlay" role="presentation" onclick={(e) => e.target === e.currentTarget && close()}>
    {#if which === 'pricecheck'}
      <PriceCheck code={pcCode} {currency} onclose={close} />
    {:else if which === 'quantity'}
      <ValuePrompt
        title="Quantity - {cart.rows[cart.selected]?.name ?? ''}"
        bind:value={qtyValue}
        submitLabel="Set quantity"
        onsubmit={applyQty}
        oncancel={close}
      />
    {:else if which === 'discount'}
      <DiscountModal {currency} onclose={close} />
    {:else if which === 'more'}
      <MoreModal
        onclose={close}
        {onlock}
        {onswitch}
        onheld={() => open('held')}
        onlookup={() => open('lookup')}
        onmpesa={() => open('mpesa')}
        onshift={(m) => open(m)}
      />
    {:else if which === 'shiftopen' || which === 'shiftcash' || which === 'shiftclose' || which === 'shiftreport'}
      <ShiftFlow mode={which} {currency} onclose={close} />
    {:else if which === 'unknown'}
      <UnknownBarcode code={unknownCode} {onsync} onclose={close} />
    {/if}
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: rgb(4 10 24 / 0.55);
    display: grid;
    place-items: center;
    z-index: 40;
  }
</style>
