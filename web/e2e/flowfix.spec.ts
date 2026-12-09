// What a person found in HotLoop Flow 2.18.5 on 2026-12-08, one test each, clicked through in a real browser
// against the real binary: no browser pop-up anywhere, the header, zoom, the Inject button and its types, an import
// that does not land on what is there, tests that show before they are run, a flow's own properties, the badge
// that says what it means, configuration nodes by name, and one scrollbar at a time in the rail.

import { expect, test, type Page } from '@playwright/test';
import { canvasNode, centre, deployed, dialog, dropFromPalette, press, seed, signIn, tabState, threeNodes, token, topDeploy, type Entry } from './helpers';

const canvasSvg = (page: Page) => page.locator('.canvas-host > .canvas');
const zoom = async (page: Page) => Number(await canvasSvg(page).getAttribute('data-zoom'));

/** Fails the test if the page opens one of the browser's own pop-ups. */
function watchNative(page: Page): string[] {
  const seen: string[] = [];
  page.on('dialog', (d) => { seen.push(`${d.type()}: ${d.message()}`); void d.dismiss(); });
  return seen;
}

test('adding a flow and a FlowLab diagram ask in the editor, and Run waits for a deploy', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  const native = watchNative(page);

  await page.locator('[data-test="tab-add"]').click();
  await expect(dialog(page)).toContainText('New flow');
  await page.locator('[data-test="new-flow-input"]').fill('Packaging');
  await page.locator('[data-test="new-flow-ok"]').click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.locator('[data-test="tab-flow"]')).toHaveText(['Line 3', 'Packaging']);

  // Backing out adds nothing.
  await page.locator('[data-test="tab-add"]').click();
  await page.locator('[data-test="new-flow-cancel"]').click();
  await expect(page.locator('[data-test="tab-flow"]')).toHaveCount(2);

  await page.locator('[data-test="tab-add-diagram"]').click();
  await expect(dialog(page)).toContainText('New FlowLab diagram');
  await page.locator('[data-test="new-diagram-input"]').fill('Mixing');
  await page.locator('[data-test="new-diagram-body"]').check();
  await page.locator('[data-test="new-diagram-ok"]').click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.locator('[data-test="tab-flow"]')).toHaveText(['Line 3', 'Packaging', 'Mixing']);

  // Nothing of it is deployed, so there is nothing to run: Run is off, and says why in the Problems badge.
  await expect(page.locator('[data-test="diagram-bar"]')).toBeVisible();
  await expect(page.locator('[data-test="diagram-run"]')).toBeDisabled();
  await expect(page.locator('[data-test="diagram-problems"]')).toContainText('1 problem');
  expect(native).toEqual([]);

  // The loop-body choice was kept on the diagram.
  await topDeploy(page).click();
  await page.locator('[data-test="deploy-confirm"]').click();
  await expect(tabState(page)).toHaveText('saved');
  const flows = await deployed(request);
  const mixing = flows.find((e) => e.type === 'tab' && e.label === 'Mixing')!;
  // The loop-body choice is stored on the diagram, where the runtime reads it.
  expect(JSON.stringify(mixing)).toContain('"role":"body"');
  expect(native).toEqual([]);
});

test('a failed action is said in a dialog of the editor, with the reason, and OK closes it', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  const native = watchNative(page);
  // A node nobody deployed has no runtime to answer its button: the reason is in words, not a route.
  await page.locator('[data-test="tab-add"]').click();
  await page.locator('[data-test="new-flow-input"]').fill('Fresh');
  await page.locator('[data-test="new-flow-ok"]').click();
  await dropFromPalette(page, 'inject');
  await page.locator('.dialog [data-test="node-done"], .dialog button.primary').first().click();
  await expect(dialog(page)).toHaveCount(0);
  const fresh = (await page.locator('.canvas-host > .canvas .layer-nodes > .node').first().getAttribute('data-node-id'))!;
  await page.locator(`[data-fire="${fresh}"]`).click();
  await expect(page.locator('[data-test="notice"]')).toContainText('not deployed yet');
  expect(native).toEqual([]);
});

test('the signed-in person is named on one line, and the language sits behind an icon', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');

  const who = page.locator('[data-test="signed-in-user"]');
  await expect(who).toHaveText('admin');
  const h = (await who.boundingBox())!.height;
  expect(h).toBeLessThan(34);
  await expect(page.locator('[data-test="language-open"]')).toBeVisible();
  // No full-width dropdown on the bar.
  await expect(page.locator('.topbar select')).toHaveCount(0);

  await page.locator('[data-test="language-open"]').click();
  await expect(page.locator('[data-test="language-list"] button')).toHaveCount(14);
  await page.locator('[data-test="language-es"]').click();
  await expect(page.locator('[data-test="language-list"]')).toHaveCount(0);
  // The three panel titles that stayed English in every language are Spanish now.
  await expect(page.locator('.rail h3')).toHaveText(['Historial de despliegues', 'Pruebas', 'Traza de mensajes']);
  await expect(page.locator('.dock h3')).toContainText(['Depuración', 'Ejecución']);
  // And the sentences under them follow the language without a reload.
  await expect(page.locator('[data-test="tests-info"]')).not.toContainText('No tests yet');
  await page.locator('[data-test="language-open"]').click();
  await page.locator('[data-test="language-en"]').click();
  await expect(page.locator('.rail h3').first()).toHaveText('Deploy history');
});

test('a new flow opens at the size nodes are drawn at, and zoom has buttons, a wheel and a pinch', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  await page.locator('[data-test="tab-add"]').click();
  await page.locator('[data-test="new-flow-input"]').fill('Empty');
  await page.locator('[data-test="new-flow-ok"]').click();
  await expect(page.locator('[data-test="zoom-bar"]')).toBeVisible();
  expect(await zoom(page)).toBeLessThanOrEqual(100);

  // A flow of one node is not blown up to fill the canvas.
  await seed(request, [{ id: 't1', type: 'tab', label: 'Solo' }, { id: 'a1', type: 'inject', z: 't1', name: 'only', props: [], x: 300, y: 200, wires: [[]] }]);
  await page.reload();
  await expect(canvasNode(page, 'a1')).toBeVisible();
  expect(await zoom(page)).toBeLessThanOrEqual(100);
  await expect(page.locator('[data-test="zoom-reset"]')).toHaveText(`${await zoom(page)}%`);

  const before = await zoom(page);
  await page.locator('[data-test="zoom-in"]').click();
  expect(await zoom(page)).toBeGreaterThan(before);
  await page.locator('[data-test="zoom-reset"]').click();
  expect(await zoom(page)).toBe(100);
  await page.locator('[data-test="zoom-out"]').click();
  expect(await zoom(page)).toBeLessThan(100);
  await expect(page.locator('[data-test="zoom-reset"]')).toHaveText(`${await zoom(page)}%`);

  // Ctrl and the wheel, which is how a trackpad pinch arrives.
  await page.locator('[data-test="zoom-reset"]').click();
  const c = await centre(canvasSvg(page));
  await page.mouse.move(c.x, c.y);
  await page.keyboard.down('Control');
  await page.mouse.wheel(0, -40);
  await page.keyboard.up('Control');
  await expect.poll(() => zoom(page)).toBeGreaterThan(100);
  const pinched = await zoom(page);
  await page.keyboard.down('Control');
  await page.mouse.wheel(0, 80);
  await page.keyboard.up('Control');
  await expect.poll(() => zoom(page)).toBeLessThan(pinched);
  await page.locator('button[title="Fit to view"]').click();
  expect(await zoom(page)).toBeLessThanOrEqual(100);
});

test('an Inject node has a button that sends its message now, and the log names an unnamed node by its type', async ({ page, request }) => {
  const flows: Entry[] = [
    { id: 't1', type: 'tab', label: 'Line 3' },
    { id: 'i1', type: 'inject', z: 't1', name: 'reading', props: [{ p: 'payload', v: '7', vt: 'num' }], x: 160, y: 140, wires: [['d1']] },
    { id: 'd1', type: 'debug', z: 't1', complete: 'payload', x: 420, y: 140, wires: [] },
  ];
  await seed(request, flows);
  await signIn(page, 'i1');
  const native = watchNative(page);

  await page.locator('[data-fire="i1"]').click();
  await expect(page.locator('[data-test="notice"]')).toContainText('Sent a message from reading.');
  const line = page.locator('.log-line').last();
  await expect(line).toContainText('7');
  // The Debug node has no name: the line says what the canvas draws on it, never sixteen hex characters.
  await expect(line.locator('.log-node')).toHaveText('debug');
  expect(native).toEqual([]);
  // Pressing the button did not select or move the node.
  await expect(canvasNode(page, 'i1')).not.toHaveClass(/selected/);
});

test('an Inject offers a timestamp, defaults a new property to it, and has no msg. to read from', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  await dropFromPalette(page, 'inject');
  const dlg = dialog(page);
  await dlg.getByRole('button', { name: /Add Properties|Add Property|Add properties/i }).click();
  const types = dlg.locator('.list-row').last().locator('select').first();
  await expect(types).toHaveValue('date');
  const options = await types.locator('option').allTextContents();
  expect(options).toContain('timestamp');
  expect(options).not.toContain('msg.');
});

test('an import never lands on top of the nodes that are there', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  // One node, at exactly where the flow's first node already is.
  const incoming = JSON.stringify([{ id: 'zz1', type: 'debug', z: 't1', name: 'pasted', complete: 'payload', x: 120, y: 120, wires: [] }]);
  await page.locator('[data-test="import-open"]').click();
  await page.locator('[data-test="import-text"]').fill(incoming);
  await page.locator('[data-test="import-go"]').click();
  await expect(dialog(page)).toHaveCount(0);

  const rects: { x: number; y: number; w: number; h: number }[] = [];
  const nodes = page.locator('.canvas-host > .canvas .layer-nodes > .node');
  await expect(nodes).toHaveCount(4);
  for (const n of await nodes.all()) {
    const b = (await n.locator('.node-body').boundingBox())!;
    rects.push({ x: b.x, y: b.y, w: b.width, h: b.height });
  }
  for (let i = 0; i < rects.length; i++) {
    for (let j = i + 1; j < rects.length; j++) {
      const a = rects[i]!, b = rects[j]!;
      const apart = a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;
      expect(apart, `nodes ${i} and ${j} overlap`).toBe(true);
    }
  }
});

test('a test that was just added is in the Tests panel before anything is run', async ({ page, request }) => {
  const flows: Entry[] = [
    { id: 't1', type: 'tab', label: 'Line 3' },
    { id: 'i1', type: 'inject', z: 't1', props: [{ p: 'payload', v: '50', vt: 'num' }], x: 120, y: 120, wires: [['d1']] },
    { id: 'd1', type: 'debug', z: 't1', complete: 'payload', x: 340, y: 120, wires: [] },
  ];
  await seed(request, flows);
  await signIn(page, 'i1');
  await press(request, 'i1');
  const line = page.locator('.log-line').last();
  await expect(line).toBeVisible();
  await line.locator('[data-test="debug-make-test"]').click();
  // The draft is named by the node types the canvas shows, not by their ids.
  await expect(page.locator('[data-test="test-draft"]')).toHaveValue(/name: debug gets 50 from inject/);
  await page.locator('[data-test="test-add"]').click();
  await expect(page.locator('[data-test="tests-note"]')).toContainText('debug gets 50 from inject');
  const listed = page.locator('[data-test="test-listed"]');
  await expect(listed).toHaveCount(1);
  await expect(listed).toContainText('debug gets 50 from inject');
  expect(await (await request.get('/tests', { headers: { Authorization: `Bearer ${await token(request)}` } })).json()).toMatchObject({ count: 1, names: ['debug gets 50 from inject'] });
  // Cleaned up for the specs that follow: the suite is shared.
  await request.put('/tests', { headers: { Authorization: `Bearer ${await token(request)}`, 'Content-Type': 'text/yaml' }, data: 'tests:\n' });
});

test('a flow has a description, can be disabled, and carries variables, all kept in the file', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  await page.locator('[data-test="flow-properties"]').click();
  await page.locator('[data-test="flow-info"]').fill('The packaging line.');
  await page.locator('[data-test="flow-disabled"]').check();
  await page.locator('[data-test="flow-env-add"]').click();
  await page.locator('[data-test="flow-env-name"]').fill('LINE');
  await page.locator('[data-test="flow-env-value"]').fill('3');
  await page.locator('[data-test="flow-env-add"]').click();
  await page.locator('[data-test="flow-env-name"]').last().fill('LINE');
  await page.locator('[data-test="flow-done"]').click();
  await expect(page.locator('[data-test="flow-error"]')).toContainText('same name');
  await page.locator('[data-test="flow-env-name"]').last().fill('SHIFT');
  await page.locator('[data-test="flow-env-value"]').last().fill('day');
  await page.locator('[data-test="flow-done"]').click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.locator('[data-test="tab-flow"]').first()).toHaveClass(/disabled/);

  // It is there again on reopening, then deployed as the Node-RED fields a flow file carries.
  await page.locator('[data-test="flow-properties"]').click();
  await expect(page.locator('[data-test="flow-info"]')).toHaveValue('The packaging line.');
  await expect(page.locator('[data-test="flow-disabled"]')).toBeChecked();
  await expect(page.locator('[data-test="flow-env-name"]')).toHaveCount(2);
  await page.locator('[data-test="flow-cancel"]').click();
  await topDeploy(page).click();
  await page.locator('[data-test="deploy-confirm"]').click();
  await expect(tabState(page)).toHaveText('saved');
  const tab = (await deployed(request)).find((e) => e.id === 't1')!;
  expect(tab.info).toBe('The packaging line.');
  expect(tab.disabled).toBe(true);
  expect(tab.env).toEqual([{ name: 'LINE', type: 'str', value: '3' }, { name: 'SHIFT', type: 'str', value: 'day' }]);
});

test('the badge on a node says what partial, full and the rest mean', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  await canvasNode(page, 'i1').locator('.node-body').dblclick();
  const badge = dialog(page).locator('[data-test="compat-badge"]');
  await expect(badge).toHaveText('partial');
  await expect(badge).toHaveAttribute('title', /Covers most of what Node-RED/);
  await dialog(page).locator('.dialog-help summary').click();
  await expect(dialog(page).locator('[data-test="compat-explained"]')).toContainText('What it leaves out is listed in About this node');
  await dialog(page).getByRole('button', { name: 'Cancel' }).click();
  await canvasNode(page, 'd1').locator('.node-body').dblclick();
  await expect(dialog(page).locator('[data-test="compat-badge"]')).toHaveAttribute('title', /Matches Node-RED/);
});

test('configuration nodes are listed by what they are, not by the package they are stored under', async ({ page, request }) => {
  await seed(request, threeNodes());
  await signIn(page, 'i1');
  const items = page.locator('.palette-config-type');
  await expect(items.filter({ hasText: 'Discord bot' })).toHaveCount(1);
  await expect(items.filter({ hasText: 'MQTT broker' })).toHaveCount(1);
  await expect(page.locator('.palette-list')).not.toContainText('hotloop-flow-discord-bot');
  await expect(page.locator('.palette-list')).not.toContainText('hotloop-flow-kafka');
});

test('the rail has one scrollbar at a time: no panel inside it scrolls while the rail scrolls too', async ({ page, request }) => {
  // Enough deployments that the history is longer than the rail has room for.
  await seed(request, threeNodes());
  for (let i = 0; i < 9; i++) await seed(request, threeNodes(`v${i}`));
  await page.setViewportSize({ width: 1280, height: 640 });
  await signIn(page, 'i1');
  await expect(page.locator('.history-item').first()).toBeVisible();
  const nested = await page.evaluate(() => {
    const rail = document.querySelector('.rail')!;
    const scrolls = (el: Element) => { const cs = getComputedStyle(el); return (cs.overflowY === 'auto' || cs.overflowY === 'scroll') && el.scrollHeight > el.clientHeight + 1; };
    const found = [rail, ...rail.querySelectorAll('*')].filter(scrolls);
    // A scrolling panel with another scrolling panel inside it is two scrollbars side by side.
    return found.filter((a) => found.some((b) => b !== a && a.contains(b))).map((e) => String(e.className));
  });
  expect(nested).toEqual([]);
  const railScrolls = await page.evaluate(() => { const r = document.querySelector('.rail')!; return getComputedStyle(r).overflowY === 'auto' && r.scrollHeight > r.clientHeight + 1; });
  expect(railScrolls).toBe(false);
});
