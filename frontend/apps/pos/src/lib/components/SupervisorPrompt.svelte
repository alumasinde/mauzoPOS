<script lang="ts">
  // The one supervisor-PIN prompt. It sits above every other screen (the
  // payment drawer included), so approval can be asked for anywhere.
  import { Icon } from '@mauzo/ui';
  import { access } from '../access.svelte';
  import PinPad from './PinPad.svelte';

  function onkey(e: KeyboardEvent) {
    if (access.pending && e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      access.cancel();
    }
  }
</script>

<svelte:window onkeydowncapture={onkey} />

{#if access.pending}
  <div class="overlay" role="presentation">
    <div class="modal" role="dialog" aria-modal="true" aria-label="Supervisor approval">
      <div class="why">
        <Icon name="lock" size={18} />
        <span>{access.pending.reason}</span>
      </div>
      <PinPad
        title={access.pending.title ?? 'Supervisor PIN'}
        subtitle="A supervisor enters their PIN to approve"
        error={access.error}
        busy={access.busy}
        onsubmit={(pin) => void access.submitPin(pin)}
        oncancel={() => access.cancel()}
      />
    </div>
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 80;
    display: grid;
    place-items: center;
    background: rgb(4 10 24 / 0.6);
  }
  .modal {
    width: min(420px, 92vw);
    background: var(--color-surface);
    border-radius: var(--radius-lg);
    padding: var(--space-5);
    box-shadow: 0 12px 40px rgb(0 0 0 / 0.35);
    animation: pop 0.12s ease-out;
  }
  .why {
    display: flex;
    align-items: flex-start;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    font-weight: 600;
    color: var(--color-warning-text, #7a4b00);
    background: color-mix(in srgb, var(--color-warning, #f5a524) 16%, var(--color-surface));
  }
  @keyframes pop {
    from {
      transform: scale(0.97);
      opacity: 0;
    }
  }
</style>
