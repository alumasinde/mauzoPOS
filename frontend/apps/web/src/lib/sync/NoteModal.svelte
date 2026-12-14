<script lang="ts">
  // Asks for the short note every sync resolution must carry.
  import { Button, Modal } from '@mauzo/ui';

  let {
    title,
    prompt,
    action,
    busy = false,
    onconfirm,
    onclose,
  }: {
    title: string;
    prompt: string;
    action: string;
    busy?: boolean;
    onconfirm: (note: string) => void;
    onclose: () => void;
  } = $props();

  let note = $state('');
</script>

<Modal open {title} {onclose} locked={busy}>
  <p class="prompt">{prompt}</p>
  <textarea
    bind:value={note}
    rows="3"
    maxlength="255"
    placeholder="e.g. Checked with the supervisor — price was correct"></textarea>
  {#snippet footer()}
    <Button variant="secondary" onclick={onclose} disabled={busy}>Cancel</Button>
    <Button loading={busy} disabled={!note.trim()} onclick={() => onconfirm(note.trim())}>{action}</Button>
  {/snippet}
</Modal>

<style>
  .prompt {
    margin: 0 0 var(--space-2);
    color: var(--color-text-muted);
    font-size: var(--text-sm);
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    padding: var(--space-2);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
    background: var(--color-surface);
    color: var(--color-text);
    font: inherit;
    resize: vertical;
  }
</style>
