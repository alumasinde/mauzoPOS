<script lang="ts">
  // KRA item classification search for the product form. Classifications
  // are downloaded from KRA when a branch device syncs its codes; before
  // that the code can still be typed by hand.
  import { etimsApi, type ItemClass } from './api.ts';

  interface Props {
    value: string;
    error?: string;
    /** Called with the class's suggested tax type when one is picked. */
    onpick?: (c: ItemClass) => void;
  }
  let { value = $bindable(''), error, onpick }: Props = $props();

  let query = $state('');
  let results = $state<ItemClass[]>([]);
  let open = $state(false);
  let failed = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let seq = 0;

  function search(q: string) {
    clearTimeout(timer);
    if (q.trim().length < 2) {
      results = [];
      return;
    }
    timer = setTimeout(async () => {
      const mine = ++seq;
      try {
        const r = await etimsApi.itemClasses(q.trim());
        if (mine === seq) {
          results = r;
          failed = false;
        }
      } catch {
        if (mine === seq) failed = true;
      }
    }, 250);
  }

  function pick(c: ItemClass) {
    value = c.code;
    query = '';
    results = [];
    open = false;
    onpick?.(c);
  }
</script>

<div class="picker">
  <label class="field">
    <span>KRA item classification</span>
    <input
      placeholder="Search (e.g. bread, soda) or type the code"
      value={query || value}
      oninput={(e) => {
        query = e.currentTarget.value;
        if (/^\d{2,10}$/.test(query.trim())) value = query.trim();
        else if (!query.trim()) value = '';
        open = true;
        search(query);
      }}
      onfocus={() => (open = true)}
      onblur={() => setTimeout(() => (open = false), 150)}
      aria-invalid={!!error}
    />
    {#if error}<small class="err">{error}</small>
    {:else if failed}<small class="hint">Search unavailable — type the code from the KRA list.</small>
    {:else}<small class="hint">
        Required for eTIMS. Downloaded from KRA with the branch device codes.
      </small>{/if}
  </label>
  {#if open && results.length}
    <ul class="menu" role="listbox">
      {#each results as c (c.code)}
        <li>
          <button type="button" onmousedown={() => pick(c)}>
            <strong>{c.code}</strong>
            <span>{c.name}</span>
            {#if c.tax_code}<em>tax {c.tax_code}</em>{/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .picker {
    position: relative;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
  }
  .field span {
    font-weight: 500;
    color: var(--text-muted, #667);
  }
  input {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--border, #d8dce3);
    border-radius: 6px;
    font: inherit;
    background: var(--surface, #fff);
  }
  .hint {
    color: var(--text-muted, #667);
    font-size: 0.72rem;
  }
  .err {
    color: var(--danger, #c0392b);
    font-size: 0.75rem;
  }
  .menu {
    position: absolute;
    z-index: 20;
    left: 0;
    right: 0;
    top: 100%;
    margin: 2px 0 0;
    padding: 4px 0;
    list-style: none;
    max-height: 240px;
    overflow: auto;
    background: var(--color-surface, #fff);
    border: 1px solid var(--color-border, #d8dce3);
    border-radius: 6px;
    box-shadow: 0 6px 20px rgb(0 0 0 / 12%);
  }
  .menu button {
    display: flex;
    gap: 0.5rem;
    width: 100%;
    padding: 0.4rem 0.6rem;
    border: none;
    background: none;
    font: inherit;
    font-size: 0.82rem;
    text-align: left;
    cursor: pointer;
  }
  .menu button:hover {
    background: var(--color-surface-muted, #f3f5f8);
  }
  .menu span {
    flex: 1;
  }
  .menu em {
    color: var(--text-muted, #667);
    font-style: normal;
    font-size: 0.75rem;
  }
</style>
