<script lang="ts">
  // The few icons the editor uses, drawn as plain strokes. No icon font, nothing to fetch.
  interface Props { name: 'fit' | 'search' | 'plus' | 'minus' | 'x' | 'globe' | 'user'; size?: number }
  let { name, size = 16 }: Props = $props();
</script>

<svg width={size} height={size} viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
  {#if name === 'fit'}
    <!-- Fit to view: a target, a view brought back to the middle. The four-corner frame it had before is the fullscreen glyph, and it was taken for one. -->
    <circle cx="8" cy="8" r="4" /><circle cx="8" cy="8" r="1" /><path d="M8 1.5v2.5M8 12v2.5M1.5 8H4M12 8h2.5" />
  {:else if name === 'minus'}
    <path d="M3 8h10" />
  {:else if name === 'globe'}
    <circle cx="8" cy="8" r="6" /><path d="M2 8h12M8 2c2 1.8 3 3.8 3 6s-1 4.2-3 6c-2-1.8-3-3.8-3-6s1-4.2 3-6z" />
  {:else if name === 'user'}
    <circle cx="8" cy="5.5" r="2.6" /><path d="M2.8 14c.4-2.7 2.5-4.2 5.2-4.2s4.8 1.5 5.2 4.2" />
  {:else if name === 'search'}
    <circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5L14 14" />
  {:else if name === 'plus'}
    <path d="M8 3v10M3 8h10" />
  {:else}
    <path d="M3 3l10 10M13 3L3 13" />
  {/if}
</svg>
