<script lang="ts">
  import { tr } from '../../lib/i18n.svelte';
  // A new FlowLab diagram: its name, and whether it is the body of a loop. It
  // takes the place of the two browser pop-ups (a prompt for the name, then a
  // confirm for the loop) the editor used to open one after the other.
  import Dialog from './Dialog.svelte';

  interface Props {
    initial: string;
    done: (answer: { name: string; body: boolean } | null) => void;
  }
  let { initial, done }: Props = $props();

  let name = $state(initial);
  let body = $state(false);
  let input: HTMLInputElement | undefined = $state();
  $effect(() => {
    input?.focus();
    input?.select();
  });

  function ok(): void {
    const v = name.trim();
    if (v === '') return;
    done({ name: v, body });
  }
</script>

<Dialog title={tr('dialogs.newdiagram.title')} size="narrow" backdropClose onclose={() => done(null)}>
  <div class="field">
    <label for="new-diagram-name">{tr('editor.name')}</label>
    <input id="new-diagram-name" type="text" bind:this={input} bind:value={name} data-test="new-diagram-input" onkeydown={(e) => { if (e.key === 'Enter') ok(); }} />
  </div>
  <div class="field">
    <label class="field-inline"><input type="checkbox" bind:checked={body} data-test="new-diagram-body" />{tr('dialogs.newdiagram.loop_body')}</label>
    <div class="field-help">{tr('dialogs.newdiagram.loop_body_help')}</div>
  </div>
  {#snippet foot()}
    <div class="spacer"></div>
    <button class="ghost" type="button" data-test="new-diagram-cancel" onclick={() => done(null)}>{tr('dialogs.asktext.cancel')}</button>
    <button class="primary" type="button" data-test="new-diagram-ok" onclick={ok}>{tr('dialogs.asktext.create')}</button>
  {/snippet}
</Dialog>
