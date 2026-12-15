<script lang="ts">
  // Online / outbox indicator in the top bar: online dot, sales waiting to
  // upload (with when the next retry is), and refused sales that need a
  // person. Clicking it runs a sync now.
  import type { Status } from '../desktop';

  let { status, now, onsync }: { status: Status | null; now: Date; onsync: () => void } = $props();

  const pending = $derived(status?.pending_sales ?? 0);
  const failed = $derived(status?.failed_sales ?? 0);
  const other = $derived(status?.other_business ?? 0);

  /** "3 min" / "45 s" between now and an RFC3339 time (past or future). */
  function span(iso: string | undefined): string {
    if (!iso) return '';
    const t = Date.parse(iso);
    if (Number.isNaN(t)) return '';
    const s = Math.max(0, Math.round(Math.abs(t - now.getTime()) / 1000));
    if (s < 60) return `${s} s`;
    const m = Math.round(s / 60);
    return m < 60 ? `${m} min` : `${Math.round(m / 6) / 10} h`;
  }

  const retryIn = $derived.by(() => {
    const iso = status?.next_attempt_at;
    if (!iso || Date.parse(iso) <= now.getTime()) return '';
    return span(iso);
  });

  const title = $derived.by(() => {
    if (!status) return 'Checking connection…';
    const lines: string[] = [
      status.online
        ? `Online · catalog synced ${status.last_sync || 'never'}`
        : 'Offline - sales are kept on this till and upload automatically',
    ];
    if (pending > 0) {
      lines.push(
        `${pending} sale${pending === 1 ? '' : 's'} waiting to upload (oldest ${span(status.oldest_pending_at)} ago)`,
      );
      if (retryIn) lines.push(`Next try in ${retryIn}`);
      if (status.last_error) lines.push(`Last problem: ${status.last_error}`);
    }
    if (failed > 0) lines.push(`${failed} refused by the server - open More → Needs attention`);
    if (other > 0) lines.push(`${other} kept for the business this till was paired with before`);
    lines.push('Click to sync now');
    return lines.join('\n');
  });
</script>

<button class="sync" class:on={status?.online} class:warn={pending > 0 && !!retryIn} {title} onclick={onsync}>
  <i></i>{status?.online ? 'Online' : 'Offline'}
  {#if pending > 0}
    <em class="pend">
      {pending} waiting{#if retryIn}&nbsp;· retry {retryIn}{/if}
    </em>
  {/if}
  {#if failed > 0}<em class="pend bad">{failed} need attention</em>{/if}
</button>

<style>
  .sync {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    cursor: pointer;
    white-space: nowrap;
  }
  .sync i {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--color-danger);
  }
  .sync.on i {
    background: #3ddc74;
  }
  .sync.on.warn i {
    background: #f5b301;
  }
  .pend {
    font-style: normal;
    background: rgb(255 255 255 / 0.16);
    color: #fff;
    font-size: 0.68rem;
    border-radius: 8px;
    padding: 1px 6px;
  }
  .pend.bad {
    background: var(--color-danger);
  }
</style>
