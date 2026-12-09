<script lang="ts">
  // The language, behind a small icon. People change it once, if at all, so it
  // is a button with a list under it and not a wide control in the toolbar. Each
  // language is written in itself, so a person who opened the editor in a
  // language they do not read can still find theirs.
  import { LANGUAGES, lang, setLanguage, tr } from '../lib/i18n.svelte';
  import Icon from './Icon.svelte';

  let open = $state(false);
  let root: HTMLElement | undefined = $state();

  function pick(code: string): void {
    open = false;
    void setLanguage(code);
  }
  function outside(e: Event): void {
    if (open && root && !root.contains(e.target as Node)) open = false;
  }
  function key(e: KeyboardEvent): void {
    if (open && e.key === 'Escape') {
      open = false;
      root?.querySelector<HTMLElement>('button.lang-button')?.focus();
    }
  }
</script>

<svelte:document onpointerdown={outside} onkeydown={key} />

<div class="lang-menu" bind:this={root}>
  <button
    class="ghost icon lang-button"
    type="button"
    data-test="language-open"
    title={tr('lang.label')}
    aria-label={tr('lang.label')}
    aria-haspopup="menu"
    aria-expanded={open}
    onclick={() => (open = !open)}
  ><Icon name="globe" /><span class="lang-code" aria-hidden="true">{lang().split('-')[0]}</span></button>
  {#if open}
    <ul class="lang-list" role="menu" data-test="language-list">
      {#each LANGUAGES as l (l.code)}
        <li role="none">
          <button type="button" role="menuitemradio" aria-checked={l.code === lang()} class="ghost" class:current={l.code === lang()} data-test="language-{l.code}" lang={l.code} onclick={() => pick(l.code)}>{l.name}</button>
        </li>
      {/each}
    </ul>
  {/if}
</div>
