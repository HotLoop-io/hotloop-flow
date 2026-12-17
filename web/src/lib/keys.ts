// The keyboard module every HotLoop screen shares (the same file lives in core, Flow and Cascade).
//
//   Escape         closes the top-most layer (dialog, menu, drawer, popover) and gives focus back to what opened it
//   Mod+K, /       open the search or command palette, when the screen has one
//   ?              the shortcut sheet: every shortcut registered on this screen, in the page's language
//   paste          an image or file on the clipboard goes to the screen's upload target; plain text is never touched
//
// Keys are never taken from text fields (input, textarea, select, contenteditable, role=textbox, terminals,
// anything marked data-keys-ignore), and Escape is the only key that reaches into one, because a person
// typing in a dialog still expects Escape to leave it. Browser and OS keys are refused at registration.

import messages from './keys.messages.json' with { type: 'json' };

export interface Shortcut {
  /** One of the known ids below (translated) or a free label. */
  id: string;
  /** "mod+k", "?", "/", "delete", "mod+shift+z". `mod` is Ctrl, or Cmd on a Mac. */
  keys: string;
  /** The text shown on the sheet when `id` is not a known id. */
  label?: string;
  /** Return false when the key wasn't for this screen after all (nothing selected), so the browser keeps it. */
  run: (e: KeyboardEvent) => void | boolean;
  /** Fires even while a text field has focus (Mod+K, Mod+S). Default false. */
  inText?: boolean;
  group?: 'general' | 'editing';
  /** Works, but shares a sheet row with another entry (Backspace beside Delete). */
  hidden?: boolean;
}

/** A row on the sheet for a key the browser handles itself (copy, cut, paste), so it isn't registered as a handler. */
export interface Described { id: string; keys: string; label?: string; group?: 'general' | 'editing' }

const MESSAGES = messages as Record<string, Record<string, string>>;

/** The languages the sheet speaks: every language HotLoop ships. */
export const SHEET_LANGUAGES = Object.keys(MESSAGES);
const EN = MESSAGES.en as Record<string, string>;
export const SHEET_KEYS = Object.keys(EN);

export function sheetText(id: string, lang = document.documentElement.lang || 'en'): string | undefined {
  const base = lang.split('-')[0] ?? 'en';
  const l = lang in MESSAGES ? lang : lang.startsWith('zh') ? 'zh-Hans' : base in MESSAGES ? base : 'en';
  return MESSAGES[l]?.[id] ?? EN[id];
}

/** Keys the browser or the OS owns. Registering one is refused, so no screen can take them. */
const RESERVED = /^(mod\+(w|t|n|r|l|q|p|o|j|h|f4|tab|shift\+(t|n|w|r|i|j|delete)|\d)|alt\+(f4|left|right|tab)|f5|f11|f12|ctrl\+tab|ctrl\+shift\+tab)$/;

export function isReserved(spec: string): boolean {
  return RESERVED.test(spec.toLowerCase().replace(/\s+/g, ''));
}

/** True when the key press belongs to whatever is being typed into, not to the screen. */
export function isTyping(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  if (!el || !el.closest) return false;
  if (el.closest('[data-keys-ignore], .xterm, iframe, [role="textbox"], [contenteditable=""], [contenteditable="true"]')) return true; // i18n-ignore: a key name or CSS, not a word
  const tag = el.tagName;
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (tag === 'INPUT') {
    const ty = (el as HTMLInputElement).type;
    return !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file', 'image'].includes(ty);
  }
  return false;
}

export function matches(spec: string, e: KeyboardEvent): boolean {
  const parts = spec.toLowerCase().split('+');
  let key = parts.pop() as string;
  if (spec.endsWith('++')) key = '+';
  const want = new Set(parts);
  const mod = e.ctrlKey || e.metaKey;
  if (want.has('mod') !== mod) return false;
  if (want.has('alt') !== e.altKey) return false;
  // "?" is Shift+/ on most layouts, so Shift is part of the character, not a modifier, for printable keys.
  const printable = key.length === 1 && !/[a-z0-9]/.test(key);
  if (!printable && want.has('shift') !== e.shiftKey) return false;
  return e.key.toLowerCase() === key;
}

interface Layer { el: Element | null; close: () => void; opener: HTMLElement | null }
const layers: Layer[] = [];
const shortcuts: Shortcut[] = [];
const described: Described[] = [];
const pasters: Array<(files: File[]) => void | boolean> = [];
let installed = false;
let sheetEl: HTMLElement | null = null;
let sheetLayerOff: (() => void) | null = null;

/**
 * Registers a layer. Escape closes the most recent one and returns focus to the element that was focused when
 * it opened (or `opener`). Call the returned function when the layer closes some other way.
 */
export function pushLayer(el: Element | null, close: () => void, opener?: HTMLElement | null): () => void {
  install();
  const layer: Layer = { el, close, opener: opener ?? (document.activeElement as HTMLElement | null) };
  layers.push(layer);
  return () => { const i = layers.indexOf(layer); if (i >= 0) layers.splice(i, 1); };
}

/** Svelte action: `use:layer={{ close }}` on a dialog, menu or popover that is only in the DOM while open. */
export function layer(node: HTMLElement, opts: { close: () => void; opener?: HTMLElement | null }) {
  let off = pushLayer(node, opts.close, opts.opener);
  return {
    update(o: { close: () => void; opener?: HTMLElement | null }) { off(); off = pushLayer(node, o.close, o.opener); },
    destroy() { off(); },
  };
}

export function layerCount(): number { return layers.length; }

/** Registers shortcuts for the life of a screen. Returns the function that removes them. */
export function register(list: Shortcut[]): () => void {
  install();
  const ok = list.filter((s) => {
    if (isReserved(s.keys)) { console.warn('keys: refused a reserved key', s.keys); return false; }
    return true;
  });
  shortcuts.push(...ok);
  return () => { for (const s of ok) { const i = shortcuts.indexOf(s); if (i >= 0) shortcuts.splice(i, 1); } };
}

/** Lists keys on the sheet without taking them. */
export function describe(rows: Described[]): () => void {
  described.push(...rows);
  return () => { for (const r of rows) { const i = described.indexOf(r); if (i >= 0) described.splice(i, 1); } };
}

/** Sends pasted images and files to `fn` while the screen is up. The most recent registration wins. */
/** `fn` returns false to decline (a file type it has no use for), and the browser then pastes as it would have. */
export function onPasteFiles(fn: (files: File[]) => void | boolean): () => void {
  install();
  pasters.push(fn);
  return () => { const i = pasters.indexOf(fn); if (i >= 0) pasters.splice(i, 1); };
}

/** Svelte action form of onPasteFiles. */
export function pasteFiles(_node: HTMLElement, fn: (files: File[]) => void | boolean) {
  let off = onPasteFiles(fn);
  return { update(f: (files: File[]) => void | boolean) { off(); off = onPasteFiles(f); }, destroy() { off(); } };
}

/** Does a file input's `accept` list take this file? No `accept` takes anything. */
function accepts(input: HTMLInputElement, f: File): boolean {
  const a = input.accept.trim();
  if (!a) return true;
  return a.split(',').some((raw) => {
    const t = raw.trim().toLowerCase();
    if (t.startsWith('.')) return f.name.toLowerCase().endsWith(t);
    if (t.endsWith('/*')) return f.type.toLowerCase().startsWith(t.slice(0, -1));
    return f.type.toLowerCase() === t;
  });
}

/**
 * Puts pasted files into the file input the person is looking at: the first one, inside `root`, that is not
 * hidden by a hidden ancestor and takes the files. The input's own change handler then does exactly what a
 * chosen file does. Returns false when there is no such input, so the paste is left to the browser.
 */
export function pasteToFileInput(files: File[], root: ParentNode = document): boolean {
  for (const input of Array.from(root.querySelectorAll<HTMLInputElement>('input[type="file"]'))) {
    if (input.disabled || input.closest('[hidden], [inert]')) continue; // i18n-ignore: a key name or CSS, not a word
    const take = input.multiple ? files.filter((f) => accepts(input, f)) : files.filter((f) => accepts(input, f)).slice(0, 1);
    if (!take.length) continue;
    const dt = new DataTransfer();
    for (const f of take) dt.items.add(f);
    input.files = dt.files;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    input.dispatchEvent(new Event('change', { bubbles: true }));
    return true;
  }
  return false;
}

function keydown(e: KeyboardEvent): void {
  if (e.defaultPrevented || e.isComposing) return;
  if (e.key === 'Escape') {
    const top = layers[layers.length - 1];
    if (!top) return;
    e.preventDefault();
    layers.pop();
    top.close();
    const back = top.opener;
    if (back && back.isConnected) queueMicrotask(() => back.focus());
    return;
  }
  const typing = isTyping(e.target);
  for (let i = shortcuts.length - 1; i >= 0; i--) {
    const s = shortcuts[i]!;
    if (typing && !s.inText) continue;
    if (!matches(s.keys, e)) continue;
    if (s.run(e) === false) continue;
    e.preventDefault();
    return;
  }
  if (!typing && e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); toggleSheet(); }
}

function paste(e: ClipboardEvent): void {
  const fn = pasters[pasters.length - 1];
  if (!fn || e.defaultPrevented) return;
  const files = Array.from(e.clipboardData?.files ?? []);
  if (!files.length) return;
  // A paste with text in it, into a text field, is a text paste: leave it alone.
  if (isTyping(e.target) && (e.clipboardData?.getData('text/plain') ?? '') !== '') return;
  if (fn(files) === false) return;
  e.preventDefault();
}

function install(): void {
  if (installed || typeof document === 'undefined') return;
  installed = true;
  document.addEventListener('keydown', keydown);
  document.addEventListener('paste', paste);
}

/** Call once at start-up. The register/pushLayer/onPasteFiles calls also install, so this is only for screens that register nothing. */
export function installKeys(): void { install(); }

function keyLabel(spec: string): string {
  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || '');
  return spec.split('+').map((p) => {
    const l = p.toLowerCase();
    if (l === 'mod') return mac ? '⌘' : 'Ctrl'; // i18n-ignore: a key name or CSS, not a word
    if (l === 'shift') return mac ? '⇧' : 'Shift'; // i18n-ignore: a key name or CSS, not a word
    if (l === 'alt') return mac ? '⌥' : 'Alt'; // i18n-ignore: a key name or CSS, not a word
    if (l.startsWith('arrow')) return { arrowleft: '←', arrowright: '→', arrowup: '↑', arrowdown: '↓' }[l] ?? p;
    return p.length === 1 ? p.toUpperCase() : p.charAt(0).toUpperCase() + p.slice(1);
  }).join(' + ');
}

/** The built-in rows every screen has. */
const BUILT_IN: Array<{ id: string; keys: string; group: 'general' | 'editing' }> = [
  { id: 'esc', keys: 'Escape', group: 'general' }, // i18n-ignore: a key name or CSS, not a word
  { id: 'sheet', keys: '?', group: 'general' },
];

export function sheetRows(): Array<{ id: string; text: string; keys: string; group: string }> {
  const rows = [...BUILT_IN.map((b) => ({ ...b, label: undefined as string | undefined })), ...shortcuts.filter((s) => !s.hidden).map((s) => ({ id: s.id, keys: s.keys, group: s.group ?? 'general', label: s.label })), ...described.map((s) => ({ id: s.id, keys: s.keys, group: s.group ?? 'general', label: s.label }))];
  const seen = new Set<string>();
  const out: Array<{ id: string; text: string; keys: string; group: string }> = [];
  for (const r of rows) {
    const k = r.id + '|' + r.keys;
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ id: r.id, keys: r.keys === 'Escape' ? 'Esc' : keyLabel(r.keys), group: r.group, text: r.label ?? sheetText(r.id) ?? r.id }); // i18n-ignore: a key name or CSS, not a word
  }
  return out;
}

export function closeSheet(): void {
  sheetLayerOff?.();
  sheetLayerOff = null;
  sheetEl?.remove();
  sheetEl = null;
}

export function toggleSheet(): void {
  if (sheetEl) { closeSheet(); return; }
  const opener = document.activeElement as HTMLElement | null;
  const root = document.createElement('div');
  root.className = 'keys-sheet-backdrop';
  root.setAttribute('data-keys-sheet', '');
  root.style.cssText = 'position:fixed;inset:0;z-index:2147483000;background:rgba(0,0,0,.55);display:flex;align-items:center;justify-content:center;padding:12px'; // i18n-ignore: a key name or CSS, not a word
  const box = document.createElement('div');
  box.setAttribute('role', 'dialog');
  box.setAttribute('aria-modal', 'true');
  box.setAttribute('aria-labelledby', 'keys-sheet-title');
  box.tabIndex = -1;
  box.style.cssText = 'background:var(--hl-card,var(--panel,#fff));color:var(--hl-ink,var(--text,#1a1a1a));border:1px solid var(--hl-line-strong,var(--border,#8a8880));border-radius:10px;max-width:520px;width:100%;max-height:85vh;overflow:auto;padding:16px 18px;font:14px/1.5 system-ui,sans-serif'; // i18n-ignore: a key name or CSS, not a word
  const head = document.createElement('div');
  head.style.cssText = 'display:flex;align-items:center;gap:8px;margin-bottom:8px'; // i18n-ignore: a key name or CSS, not a word
  const h = document.createElement('h2');
  h.id = 'keys-sheet-title';
  h.style.cssText = 'margin:0;font-size:16px;flex:1'; // i18n-ignore: a key name or CSS, not a word
  h.textContent = sheetText('title') ?? '';
  const x = document.createElement('button');
  x.type = 'button';
  x.textContent = '✕';
  x.setAttribute('aria-label', sheetText('close') ?? 'Close'); // i18n-ignore: a key name or CSS, not a word
  x.style.cssText = 'cursor:pointer;background:none;border:0;color:inherit;font-size:16px;min-width:32px;min-height:32px'; // i18n-ignore: a key name or CSS, not a word
  x.addEventListener('click', closeSheet);
  head.append(h, x);
  box.append(head);
  const rows = sheetRows();
  for (const g of ['general', 'editing']) {
    const gr = rows.filter((r) => r.group === g);
    if (!gr.length) continue;
    const gh = document.createElement('h3');
    gh.style.cssText = 'margin:12px 0 4px;font-size:12px;text-transform:uppercase;opacity:.7'; // i18n-ignore: a key name or CSS, not a word
    gh.textContent = sheetText(g) ?? g;
    box.append(gh);
    for (const r of gr) {
      const row = document.createElement('div');
      row.style.cssText = 'display:flex;justify-content:space-between;gap:12px;padding:4px 0;border-bottom:1px solid rgba(128,128,128,.2)'; // i18n-ignore: a key name or CSS, not a word
      const t = document.createElement('span');
      t.textContent = r.text;
      const k = document.createElement('kbd');
      k.style.cssText = 'font:12px ui-monospace,monospace;white-space:nowrap;opacity:.9'; // i18n-ignore: a key name or CSS, not a word
      k.textContent = r.keys;
      row.append(t, k);
      row.setAttribute('data-keys-row', r.id);
      box.append(row);
    }
  }
  root.append(box);
  root.addEventListener('click', (ev) => { if (ev.target === root) closeSheet(); });
  // A modal: Tab stays inside.
  box.addEventListener('keydown', (ev) => {
    if (ev.key !== 'Tab') return;
    ev.preventDefault();
    x.focus();
  });
  document.body.append(root);
  sheetEl = root;
  sheetLayerOff = pushLayer(root, () => { sheetLayerOff = null; sheetEl?.remove(); sheetEl = null; }, opener);
  x.focus();
}
