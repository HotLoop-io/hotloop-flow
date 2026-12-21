<script lang="ts">
  import { tr } from '../../lib/i18n.svelte';
  // Takes pasted or chosen flow JSON. Resolves with what was added, or null if it
  // was cancelled. A problem is shown in the dialog, which stays open.
  import { type ImportResult, importEntries, parseEntries } from '../../lib/flowio';
  import type { Graph, Point } from '../../lib/graph';
  import type { Api } from '../../lib/api';
  import Dialog from './Dialog.svelte';

  interface Props { graph: Graph; at: Point; api: Api; done: (r: ImportResult | null) => void }
  let { graph, at, api, done }: Props = $props();

  const inSubflow = graph.isSubflowScope(graph.activeTab);
  let text = $state('');
  let target = $state('here');
  let error = $state('');
  let area: HTMLTextAreaElement | undefined = $state();
  $effect(() => area?.focus());

  // What a LabVIEW VI could not give, shown before anything is added. The text
  // comes from the runtime, as an error from it does.
  let unmapped = $state<string[]>([]);
  let viName = $state('');

  async function asBase64(f: File): Promise<string> {
    const bytes = new Uint8Array(await f.arrayBuffer());
    let bin = '';
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(bin);
  }

  async function chosen(e: Event): Promise<void> {
    const all = Array.from((e.currentTarget as HTMLInputElement).files ?? []);
    const f = all[0];
    if (!f) return;
    unmapped = [];
    error = '';
    if (f.name.toLowerCase().endsWith('.vi')) {
      // several VIs chosen together are a VI and the VIs it calls: the one nothing else calls is imported
      try {
        const vis = all.filter((x) => x.name.toLowerCase().endsWith('.vi'));
        const r = vis.length > 1
          ? await api.importVIs(await Promise.all(vis.map(async (x) => ({ name: x.name, data: await asBase64(x) }))))
          : await api.importVI(f.name, await asBase64(f));
        text = JSON.stringify(r.flows, null, 2);
        unmapped = r.unmapped;
        viName = r.info?.name ?? f.name;
      } catch (err) {
        text = '';
        error = (err as Error).message;
      }
      return;
    }
    text = await f.text();
  }

  function go(): void {
    const parsed = parseEntries(text);
    if (!parsed.entries) {
      error = parsed.error ?? 'That could not be read.';
      return;
    }
    done(importEntries(graph, parsed.entries, {
      scope: graph.activeTab,
      at,
      avoidExisting: true,
      ...(target === 'new' ? { intoNewFlow: 'Imported flow' } : {}),
    }));
  }
</script>

<Dialog title={tr('dialogs.import.import')} backdropClose onclose={() => done(null)}>
  <div class="field">
    <label>{tr('dialogs.import.flow_json')}</label>
    <textarea class="code lang-json" spellcheck="false" rows="12" data-test="import-text" placeholder={tr('dialogs.import.paste_flow_json_here_or')} bind:this={area} bind:value={text}></textarea>
  </div>
  <div class="field">
    <label>{tr('dialogs.import.or_a_file')}</label>
    <input type="file" multiple accept=".json,.vi,application/json" data-test="import-file" onchange={chosen} />
  </div>
  <div class="field">
    <label>{tr('dialogs.import.put_it_on')}</label>
    <select data-test="import-target" bind:value={target}>
      <option value="here">{inSubflow ? tr('dialogs.import.this_subflow') : tr('dialogs.import.this_flow')}</option>
      <option value="new">{tr('dialogs.import.a_new_flow')}</option>
    </select>
    <div class="field-help">{tr('dialogs.import.a_file_that_brings_its')}</div>
  </div>
  {#if unmapped.length}
    <div class="field" data-test="import-unmapped">
      <label>{viName}</label>
      <ul>{#each unmapped as u}<li>{u}</li>{/each}</ul>
    </div>
  {/if}
  <div class="dialog-error" data-test="import-error">{error}</div>
  {#snippet foot()}
    <div class="spacer"></div>
    <button class="primary" type="button" data-test="import-go" onclick={go}>{tr('dialogs.import.import')}</button>
    <button class="ghost" type="button" data-test="import-cancel" onclick={() => done(null)}>{tr('dialogs.import.cancel')}</button>
  {/snippet}
</Dialog>
