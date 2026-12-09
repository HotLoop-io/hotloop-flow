<script lang="ts">
  import { tr } from '../../lib/i18n.svelte';
  // A node's settings. The form is made from the node type's descriptor, so every
  // type gets a working dialog with no front-end change, and a type this runtime
  // does not implement is edited as raw JSON and kept exactly as it was.
  import type { Descriptor, PropDef } from '../../lib/api';
  import type { FlowEntry, Graph } from '../../lib/graph';
  import { IN_KEY, OUT_KEY } from '../../lib/wiretypes';
  import { type Model, type Read, initProp, initTypes, rawOf, readProp, readRaw, readTypes } from '../../lib/propform';
  import Dialog from './Dialog.svelte';
  import PropField from './PropField.svelte';

  interface Props {
    graph: Graph;
    entry: FlowEntry;
    descriptor: Descriptor | undefined;
    done: (r: { props: Record<string, unknown> } | null) => void;
  }
  let { graph, entry, descriptor, done }: Props = $props();

  const nameProp: PropDef = { name: 'name', kind: 'string', label: tr('dialogs.nodedialog.name') };
  const hasName = !!descriptor?.props?.some((p) => p.name === 'name');
  const fields: PropDef[] = [...(hasName ? [] : [nameProp]), ...(descriptor?.props ?? [])];
  const model: Model = $state({});
  for (const p of fields) initProp(p, entry, model);

  const showTypes = !!descriptor && entry.id !== '' && !graph.isConfig(entry);
  const types = $state(initTypes(entry, graph.outputCount(entry)));
  const typesOpen = entry[IN_KEY] !== undefined || entry[OUT_KEY] !== undefined;
  let raw = $state(rawOf(entry));
  let error = $state('');

  const level = descriptor?.compatibility.level ?? '';
  /** What the badge means, in words: it was a bare word before, with nothing to say what 'partial' leaves out. */
  const levelHelp = $derived(level ? tr('dialogs.nodedialog.level_help_' + level) : '');

  function commit(): void {
    const values: Record<string, unknown> = {};
    const problems: string[] = [];
    const take = (r: Read) => {
      if (r.error) problems.push(r.error);
      else Object.assign(values, r.values);
    };
    for (const p of fields) take(readProp(p, model, entry, graph));
    if (!descriptor) take(readRaw(raw));
    if (showTypes) take(readTypes(types));
    if (problems.length > 0) {
      error = problems[0]!;
      return;
    }
    done({ props: values });
  }
</script>

<Dialog title={descriptor?.paletteLabel ?? entry.type} chip={descriptor?.color ?? ''} backdropClose focusField onclose={() => done(null)} onsubmit={commit}>
  {#snippet badge()}
    {#if descriptor}
      <span class="badge {level === 'hotloop-flow-only' ? 'only' : level}" title={[levelHelp, descriptor.compatibility.notes ?? ''].filter(Boolean).join(' ')} data-test="compat-badge">{tr('dialogs.nodedialog.level_' + level)}</span>
    {/if}
  {/snippet}

  {#if !descriptor}
    <div class="banner">
      {tr('dialogs.nodedialog.not_installed', { type: entry.type })}
    </div>
  {/if}

  {#each fields as p (p.name)}
    <PropField {p} {model} {entry} {graph} />
  {/each}

  {#if !descriptor}
    <div class="field">
      <label>{tr('dialogs.nodedialog.configuration')}</label>
      <textarea class="code lang-json" spellcheck="false" rows="10" bind:value={raw}></textarea>
    </div>
  {/if}

  {#if showTypes}
    <details class="dialog-types" data-test="types" open={typesOpen}>
      <summary>{tr('dialogs.nodedialog.types')}</summary>
      <div class="field-help">
        {tr('dialogs.nodedialog.optional_json_schemas_over_the')}
      </div>
      <div class="field">
        <label>{tr('dialogs.nodedialog.accepts_input')}</label>
        <textarea class="code lang-json" spellcheck="false" rows="4" data-test="schema-in" bind:value={types.accepts}></textarea>
      </div>
      {#each types.promises as _, i (i)}
        <div class="field">
          <label>{types.ports === 1 ? tr('dialogs.nodedialog.promises_output') : tr('dialogs.nodedialog.promises_output_n', { n: i + 1 })}</label>
          <textarea class="code lang-json" spellcheck="false" rows="4" data-test="schema-out-{i + 1}" bind:value={types.promises[i]}></textarea>
        </div>
      {/each}
    </details>
  {/if}

  {#snippet help()}
    {#if descriptor && (descriptor.help || levelHelp)}
      <details class="dialog-help">
        <summary>{tr('dialogs.nodedialog.about_this_node')}</summary>
        {#if descriptor.help}<p>{descriptor.help}</p>{/if}
        {#if levelHelp}<p data-test="compat-explained"><strong>{tr('dialogs.nodedialog.level_' + level)}.</strong> {levelHelp}</p>{/if}
        {#if descriptor.compatibility.notes}<p class="muted">{descriptor.compatibility.notes}</p>{/if}
      </details>
    {/if}
  {/snippet}

  {#snippet foot()}
    <div class="dialog-error">{error}</div>
    <span class="hint">{tr('dialogs.nodedialog.ctrlenter_finishes')}</span>
    <button class="ghost" onclick={() => done(null)}>{tr('dialogs.nodedialog.cancel')}</button>
    <button class="primary" onclick={commit}>{tr('dialogs.nodedialog.done')}</button>
  {/snippet}
</Dialog>
