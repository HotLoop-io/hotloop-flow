<script lang="ts">
  import { tr, trn } from '../../lib/i18n.svelte';
  // A flow's name and description, whether it runs, the variables its nodes can read, and taking the flow away.
  import type { FlowEntry, Graph } from '../../lib/graph';
  import { ENV_TYPES, envOf } from '../../lib/subflowenv';
  import Dialog from './Dialog.svelte';

  interface Props { graph: Graph; tab: FlowEntry; done: (o: 'saved' | 'deleted' | null) => void }
  let { graph, tab, done }: Props = $props();

  let name = $state(String(tab.label ?? ''));
  let info = $state(String(tab.info ?? ''));
  let disabled = $state(Boolean(tab.disabled));
  const rows = $state(envOf(tab).map((v) => ({ ...v })));
  let error = $state('');
  let confirming = $state(false);
  let confirmText = $state('');
  let nameInput: HTMLInputElement | undefined = $state();
  $effect(() => {
    nameInput?.focus();
    nameInput?.select();
  });

  function save(): void {
    if (name.trim() === '') { error = 'A flow needs a name.'; return; }
    const names = rows.map((r) => r.name.trim()).filter((n) => n !== '');
    if (new Set(names).size !== names.length) { error = tr('dialogs.flowprops.duplicate_variable'); return; }
    graph.updateTab(tab.id, { label: name.trim(), info, disabled, env: rows.map((r) => ({ name: r.name.trim(), type: r.type, value: r.value })) });
    done('saved');
  }
  function askDelete(): void {
    const n = graph.countOn(tab.id);
    if (graph.tabs().length <= 1) { error = 'This is the only flow. Add another before deleting it.'; return; }
    error = '';
    confirming = true;
    confirmText = n === 0
      ? tr('dialogs.flowprops.delete_empty')
      : trn('dialogs.flowprops.delete_with_nodes', n);
  }
  function reallyDelete(): void {
    const problem = graph.deleteTab(tab.id);
    if (problem) { error = problem; return; }
    done('deleted');
  }
</script>

<Dialog title={tr('dialogs.flowprops.flow')} backdropClose onclose={() => done(null)}>
  <div class="field">
    <label>{tr('dialogs.flowprops.name')}</label>
    <input type="text" data-test="flow-name" bind:this={nameInput} bind:value={name} onkeydown={(e) => { if (e.key === 'Enter') save(); }} />
  </div>
  <div class="field">
    <label for="flow-info">{tr('dialogs.flowprops.description')}</label>
    <textarea id="flow-info" rows="3" data-test="flow-info" bind:value={info}></textarea>
  </div>
  <div class="field">
    <label class="field-inline"><input type="checkbox" data-test="flow-disabled" bind:checked={disabled} />{tr('dialogs.flowprops.disabled')}</label>
    <div class="field-help">{tr('dialogs.flowprops.disabled_help')}</div>
  </div>
  <div class="field">
    <label>{tr('dialogs.flowprops.variables')}</label>
    <div>
      <div class="list-rows" data-test="flow-env">
        {#each rows as r, i (r)}
          <div class="list-row">
            <div class="list-row-fields">
              <input type="text" placeholder={tr('dialogs.flowprops.name')} data-test="flow-env-name" bind:value={r.name} />
              <div class="typed-input">
                <select bind:value={r.type}>{#each ENV_TYPES as [v, label] (v)}<option value={v}>{label}</option>{/each}</select>
                <input type="text" placeholder={tr('dialogs.flowprops.variable_value')} data-test="flow-env-value" bind:value={r.value} />
              </div>
            </div>
            <button class="icon" type="button" title={tr('dialogs.subflowprops.remove')} aria-label={tr('dialogs.subflowprops.remove')} onclick={() => rows.splice(i, 1)}>✕</button>
          </div>
        {/each}
      </div>
      <button class="ghost" type="button" data-test="flow-env-add" onclick={() => rows.push({ name: '', type: 'str', value: '' })}>{tr('dialogs.flowprops.add_variable')}</button>
    </div>
    <div class="field-help">{tr('dialogs.flowprops.variables_help')}</div>
  </div>
  <div class="dialog-error" data-test="flow-error">{error}</div>
  {#if confirming}
    <div class="field-help">
      <span data-test="flow-confirm-text">{confirmText}</span>
      <button class="ghost" type="button" data-test="flow-delete-confirm" onclick={reallyDelete}>{tr('dialogs.flowprops.yes_delete_it')}</button>
      <button class="ghost" type="button" data-test="flow-delete-cancel" onclick={() => (confirming = false)}>{tr('dialogs.flowprops.keep_it')}</button>
    </div>
  {/if}
  {#snippet foot()}
    <div class="spacer"></div>
    {#if !confirming}<button class="ghost" type="button" data-test="flow-delete" onclick={askDelete}>{tr('dialogs.flowprops.delete_flow')}</button>{/if}
    <button class="ghost" type="button" data-test="flow-cancel" onclick={() => done(null)}>{tr('dialogs.flowprops.cancel')}</button>
    <button class="primary" type="button" data-test="flow-done" onclick={save}>{tr('dialogs.flowprops.done')}</button>
  {/snippet}
</Dialog>
