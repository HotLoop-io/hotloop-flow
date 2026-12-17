import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SHEET_KEYS, SHEET_LANGUAGES, isReserved, matches, sheetText } from './keys.ts';

const ev = (o: Partial<KeyboardEvent>) => ({ key: '', ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...o }) as KeyboardEvent;

test('the sheet speaks all 13 shipped languages plus English, with every string in each', () => {
  assert.equal(SHEET_LANGUAGES.length, 14);
  for (const l of SHEET_LANGUAGES) for (const k of SHEET_KEYS) assert.ok(sheetText(k, l) && sheetText(k, l) !== '', `${l}.${k}`);
  assert.notEqual(sheetText('title', 'de'), sheetText('title', 'en'));
});

test('matching: Mod is Ctrl or Cmd, Shift is exact for letters, "?" and "/" ignore Shift', () => {
  assert.ok(matches('mod+k', ev({ key: 'k', ctrlKey: true })));
  assert.ok(matches('mod+k', ev({ key: 'K', metaKey: true })));
  assert.ok(!matches('mod+k', ev({ key: 'k' })));
  assert.ok(!matches('mod+z', ev({ key: 'z', ctrlKey: true, shiftKey: true })));
  assert.ok(matches('mod+shift+z', ev({ key: 'Z', ctrlKey: true, shiftKey: true })));
  assert.ok(matches('?', ev({ key: '?', shiftKey: true })));
  assert.ok(matches('/', ev({ key: '/' })));
  assert.ok(!matches('delete', ev({ key: 'Delete', ctrlKey: true })));
  assert.ok(matches('shift+arrowleft', ev({ key: 'ArrowLeft', shiftKey: true })));
});

test('browser and OS keys are reserved and refused', () => {
  for (const k of ['mod+w', 'mod+t', 'mod+n', 'mod+r', 'mod+l', 'alt+f4', 'f5', 'mod+tab', 'mod+1']) assert.ok(isReserved(k), k);
  for (const k of ['mod+k', 'mod+s', 'mod+d', 'mod+z', '?', '/']) assert.ok(!isReserved(k), k);
});
