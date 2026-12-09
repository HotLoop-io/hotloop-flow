<script lang="ts">
  import { tr } from '../../lib/i18n.svelte';
  // What a browser would have said with alert(), said in the editor: a title, the
  // words, and one button. Nothing behind it is blocked while it is open, and it
  // looks like every other dialog here. Escape and the button both close it.
  import Dialog from './Dialog.svelte';

  interface Props {
    title: string;
    message: string;
    done: (answer: null) => void;
  }
  let { title, message, done }: Props = $props();
</script>

<Dialog {title} size="narrow" backdropClose onclose={() => done(null)}>
  <p class="notice-text" data-test="notice-dialog-text">{message}</p>
  {#snippet foot()}
    <div class="spacer"></div>
    <button class="primary" type="button" data-test="notice-dialog-ok" onclick={() => done(null)}>{tr('dialogs.notice.ok')}</button>
  {/snippet}
</Dialog>
