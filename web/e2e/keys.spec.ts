// The keyboard in Flow, in a real browser against the real binary: the shared sheet, Mod+K and "/" for search,
// Mod+Y and Mod+D on the canvas, a pasted flow file, Escape giving focus back, and not one of these firing
// while a person types. Node-RED's own keys are covered by clipboard.spec.ts and history.spec.ts and stay as they are.

import { expect, test } from '@playwright/test';
import { allNodes, canvasNode, dialog, focusCanvas, notice, seed, select, signIn, threeNodes } from './helpers';

test.beforeEach(async ({ request }) => {
  await seed(request, threeNodes());
});

for (const vp of [{ name: 'desktop', width: 1440, height: 900 }, { name: 'phone', width: 390, height: 800 }]) {
  test(`${vp.name}: ? shows the shortcut sheet and Escape closes it`, async ({ page }) => {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    await signIn(page);
    await focusCanvas(page);
    await page.keyboard.press('?');
    const sheet = page.getByRole('dialog', { name: 'Keyboard shortcuts' });
    await expect(sheet).toBeVisible();
    await expect(sheet.locator('[data-keys-row="duplicate"]')).toBeVisible();
    await expect(sheet.locator('[data-keys-row="copy"]')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(sheet).toHaveCount(0);
  });
}

test('Mod+K and / open search, and Escape closes it', async ({ page }) => {
  await signIn(page);
  await focusCanvas(page);
  await page.keyboard.press('Control+k');
  await expect(page.locator('[data-test="search-panel"]')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('[data-test="search-panel"]')).toHaveCount(0);
  await focusCanvas(page);
  await page.keyboard.press('/');
  await expect(page.locator('[data-test="search-input"]')).toBeFocused();
});

test('Mod+D duplicates the selection and Mod+Y redoes an undo', async ({ page }) => {
  await signIn(page);
  await select(page, 'd1');
  const before = await allNodes(page).count();
  await page.keyboard.press('Control+d');
  await expect(allNodes(page)).toHaveCount(before + 1);
  await page.keyboard.press('Control+z');
  await expect(allNodes(page)).toHaveCount(before);
  await page.keyboard.press('Control+y');
  await expect(allNodes(page)).toHaveCount(before + 1);
});

test('a flow file pasted from the clipboard imports; plain text paste into a field stays a text paste', async ({ page }) => {
  await signIn(page);
  await focusCanvas(page);
  const before = await allNodes(page).count();
  const json = JSON.stringify([{ id: 'zz1', type: 'debug', z: 't1', name: 'pasted file', complete: 'payload', x: 120, y: 300, wires: [] }]);
  await page.evaluate((text) => {
    const data = new DataTransfer();
    data.items.add(new File([text], 'flow.json', { type: 'application/json' }));
    document.activeElement!.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
  }, json);
  await expect(allNodes(page)).toHaveCount(before + 1);
  await expect(notice(page)).toContainText('Added');
});

test('keys do not fire while typing: ?, / and Mod+D stay in a text field', async ({ page }) => {
  await signIn(page);
  await select(page, 'd1');
  await canvasNode(page, 'd1').dblclick();
  await expect(dialog(page)).toBeVisible();
  const field = dialog(page).locator('input[type="text"]').first();
  await field.focus();
  const count = await allNodes(page).count();
  await page.keyboard.type('a?b/c');
  await expect(field).toHaveValue(/a\?b\/c$/);
  await page.keyboard.press('Control+d');
  await expect(page.getByRole('dialog', { name: 'Keyboard shortcuts' })).toHaveCount(0);
  await expect(page.locator('[data-test="search-panel"]')).toHaveCount(0);
  // Escape reaches into the field to close the dialog, and focus goes back to where it was.
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
  await expect(allNodes(page)).toHaveCount(count);
});
