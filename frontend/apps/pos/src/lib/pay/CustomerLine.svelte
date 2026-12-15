<script lang="ts">
  // Optional customer on the sale (loyalty, receipt name); required only for
  // an on-account payment. Hidden behind a link so cash sales never ask.
  import { cart } from '../cart.svelte';
  import CustomerPick from '../components/CustomerPick.svelte';

  let { required = false }: { required?: boolean } = $props();
  let show = $state(false);
  let showPIN = $state(false);
  let pin = $state('');
  let name = $state('');
  const PIN_RE = /^[AP][0-9]{9}[A-Z]$/;
  const pinBad = $derived(pin.trim() !== '' && !PIN_RE.test(pin.trim().toUpperCase()));

  function savePIN() {
    if (pinBad) return;
    cart.setBuyer(pin, name || cart.customerName);
    showPIN = false;
  }
</script>

<div class="cust">
  {#if cart.buyerPIN}
    <span>KRA PIN: <b>{cart.buyerPIN}</b>{cart.buyerName ? ` · ${cart.buyerName}` : ''}</span>
    <button class="link" onclick={() => cart.setBuyer('', '')}>Remove</button>
  {:else if showPIN}
    <form
      class="pin"
      onsubmit={(e) => {
        e.preventDefault();
        savePIN();
      }}
    >
      <!-- svelte-ignore a11y_autofocus -->
      <input
        placeholder="Buyer KRA PIN (P051234567X)"
        bind:value={pin}
        maxlength={11}
        autofocus
        class:bad={pinBad}
        aria-invalid={pinBad}
      />
      <input placeholder="Business name (optional)" bind:value={name} maxlength={60} />
      <button type="submit" class="link" disabled={pinBad || !pin.trim()}>Add</button>
      <button type="button" class="link muted" onclick={() => (showPIN = false)}>Cancel</button>
      {#if pinBad}<small class="err">A KRA PIN is a letter, 9 digits and a letter.</small>{/if}
    </form>
  {:else}
    <button class="link" onclick={() => (showPIN = true)}>+ Buyer KRA PIN (tax invoice)</button>
  {/if}
</div>

<div class="cust">
  {#if cart.customerID}
    <span>Customer: <b>{cart.customerName}</b></span>
    <button class="link" onclick={() => cart.setCustomer('', '')}>Remove</button>
  {:else if show || required}
    <CustomerPick />
  {:else}
    <button class="link" onclick={() => (show = true)}>+ Add customer (loyalty / receipt name)</button>
  {/if}
</div>

<style>
  .pin {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .pin input {
    padding: 6px 8px;
    border: 1px solid var(--color-border);
    border-radius: 6px;
    font: inherit;
    text-transform: uppercase;
  }
  .pin input + input {
    text-transform: none;
  }
  .pin input.bad {
    border-color: var(--color-danger, #c0392b);
  }
  .err {
    width: 100%;
    color: var(--color-danger, #c0392b);
  }
  .muted {
    color: var(--color-text-muted) !important;
  }
  .cust {
    display: flex;
    gap: 10px;
    align-items: center;
    flex-wrap: wrap;
  }
  .link {
    padding: 0;
    font: inherit;
    font-weight: 600;
    color: var(--color-primary);
    background: none;
    border: 0;
    cursor: pointer;
  }
</style>
