<script lang="ts">
  import { tr } from '../lib/i18n.svelte';
  // Zoom for the canvas: closer, farther, and back to the size nodes are drawn at. Fit to what is on it is the
  // button in the top bar. The wheel and a trackpad pinch zoom too, but a person
  // who has never been told that has nowhere to start without buttons.
  import Icon from './Icon.svelte';

  interface Props {
    percent: number;
    onin: () => void;
    onout: () => void;
    onreset: () => void;
  }
  let { percent, onin, onout, onreset }: Props = $props();
</script>

<div class="zoom-bar" role="group" aria-label={tr('zoom.label')} data-test="zoom-bar">
  <button class="ghost icon" type="button" data-test="zoom-out" title={tr('zoom.out')} aria-label={tr('zoom.out')} onclick={onout}><Icon name="minus" /></button>
  <button class="ghost zoom-percent" type="button" data-test="zoom-reset" title={tr('zoom.reset')} aria-label={tr('zoom.reset')} onclick={onreset}>{percent}%</button>
  <button class="ghost icon" type="button" data-test="zoom-in" title={tr('zoom.in')} aria-label={tr('zoom.in')} onclick={onin}><Icon name="plus" /></button>
</div>
