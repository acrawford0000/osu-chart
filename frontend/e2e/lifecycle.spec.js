import { test, expect } from '@playwright/test';

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    const observers = new Set();
    const frames = new Set();
    const NativeResizeObserver = window.ResizeObserver;
    window.ResizeObserver = class extends NativeResizeObserver {
      observe(target, options) { observers.add(this); super.observe(target, options); }
      disconnect() { observers.delete(this); super.disconnect(); }
    };
    const request = window.requestAnimationFrame.bind(window);
    const cancel = window.cancelAnimationFrame.bind(window);
    window.requestAnimationFrame = callback => {
      const id = request(time => { frames.delete(id); callback(time); });
      frames.add(id);
      return id;
    };
    window.cancelAnimationFrame = id => { frames.delete(id); cancel(id); };
    let globalListeners = 0;
    const listeners = new WeakMap();
    const add = EventTarget.prototype.addEventListener;
    const remove = EventTarget.prototype.removeEventListener;
    EventTarget.prototype.addEventListener = function(type, callback, options) {
      if (this === window || this === document || this instanceof MediaQueryList) {
        let records = listeners.get(this);
        if (!records) listeners.set(this, records = new Map());
        const key = `${type}:${!!(typeof options === 'boolean' ? options : options?.capture)}`;
        let callbacks = records.get(key);
        if (!callbacks) records.set(key, callbacks = new Set());
        if (callback && !callbacks.has(callback)) { callbacks.add(callback); globalListeners++; }
      }
      return add.call(this, type, callback, options);
    };
    EventTarget.prototype.removeEventListener = function(type, callback, options) {
      const key = `${type}:${!!(typeof options === 'boolean' ? options : options?.capture)}`;
      if (listeners.get(this)?.get(key)?.delete(callback)) globalListeners--;
      return remove.call(this, type, callback, options);
    };
    window.__resources = () => ({ observers: observers.size, frames: frames.size, globalListeners });
    window.__calls = [];
    window.go = { app: { App: {
      GetCredentials: async () => ({ client_id: '1', client_secret: 'test-only' }),
      IsClientValid: async () => true,
      CreateNewClient: async () => {},
      SaveOsuAuthCredentials: async () => {},
      GetUser: async name => ({ id: name === 'one' ? 1 : 2, username: name }),
      GetStatsUpdates: async (id, mode) => {
        window.__calls.push([id, mode]);
        return Array.from({ length: 2000 }, (_, index) => ({
          timestamp: new Date(Date.UTC(2020, 0, 1) + (index * 3 + id) * 86400000).toISOString(),
          count_rank_ss: index + id, pp_rank: 10000 - index, pp_raw: index,
          playcount: index, ranked_score: String(index * 100000), total_score: String(index * 200000),
          level: 100, accuracy: 98.5, count_rank_s: index, count_rank_a: index, count300: index, count100: index, count50: index
        }));
      }
    } } };
  });
});

async function addPlayer(page, name) {
  await page.getByRole('textbox', { name: 'Enter a username' }).fill(name);
  await page.getByRole('button', { name: 'Add Player', exact: true }).click();
  await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
  await expect(page.getByText('Loading saved history…')).toHaveCount(0);
}

async function openChart(page) {
  await page.getByRole('link', { name: 'Chart', exact: true }).click();
  await expect(page.locator('canvas')).toHaveCount(1);
  return page.evaluate(async () => {
    // Use the same Vite module as the component; a second ECharts copy has its own registry.
    if (!window.__echarts) {
      const source = await (await fetch('/src/components/PlayerChart.svelte')).text();
      const match = source.match(/from\s+['"]([^'"]*echarts[^'"]*core[^'"]*)['"]/);
      if (!match) throw new Error('ECharts module URL missing: ' + source.split('\n').filter(line => line.includes('echarts')).join('\n'));
      const url = match[1];
      window.__echarts = await import(url);
    }
    return window.__echarts.getInstanceByDom(document.querySelector('[_echarts_instance_]')).id;
  });
}

async function leaveChart(page, id) {
  await page.getByRole('link', { name: 'Players', exact: true }).click();
  await expect(page.locator('canvas')).toHaveCount(0);
  expect(await page.evaluate(id => !!window.__echarts.getInstanceById(id), id)).toBe(false);
  await expect.poll(() => page.evaluate(() => window.__resources().frames)).toBe(0);
  expect(await page.evaluate(() => window.__resources().observers)).toBe(0);
}

test('100 Players/Chart round trips release charts and keep post-GC JS heap stable', async ({ page }, testInfo) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.goto('/');
  await expect(page.getByText('API connected', { exact: true })).toBeVisible();
  await addPlayer(page, 'one');
  await addPlayer(page, 'two');
  const session = await page.context().newCDPSession(page);
  async function heap() {
    await session.send('HeapProfiler.collectGarbage');
    return (await session.send('Runtime.getHeapUsage')).usedSize;
  }
  let baseline;
  let resources;
  for (let cycle = 0; cycle < 100; cycle++) {
    const id = await openChart(page);
    await leaveChart(page, id);
    if (cycle === 9) {
      baseline = await heap();
      resources = await page.evaluate(() => window.__resources());
    }
  }
  const final = await heap();
  console.info(JSON.stringify({ cycles: 100, baselineAfter10: baseline, after100: final, growthBytes: final - baseline, resources }));
  expect(await page.evaluate(() => window.__resources())).toEqual(resources);
  expect(final - baseline).toBeLessThan(8 * 1024 * 1024);
  expect(await page.evaluate(() => window.__calls.length)).toBe(2);
  expect(errors).toEqual([]);
  await testInfo.attach('memory-samples.json', { body: JSON.stringify({ cycles: 100, baselineAfter10: baseline, after100: final, growthBytes: final - baseline, resources }), contentType: 'application/json' });
});

test('fragmented tooltip, metrics, player removal, refresh and history navigation', async ({ page }) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.goto('/');
  await addPlayer(page, 'one');
  await addPlayer(page, 'two');
  const id = await openChart(page);
  const canvas = page.locator('canvas');
  const bounds = await canvas.boundingBox();
  await page.mouse.move(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
  await expect(page.locator('.nearest-point-tooltip-name')).toHaveText(['one', 'two']);
  const dates = await page.locator('.nearest-point-tooltip-row time').evaluateAll(nodes => nodes.map(node => node.dateTime));
  expect(dates).toHaveLength(2);
  expect(dates[0]).not.toBe(dates[1]);
  await expect(page.locator('.nearest-point-tooltip-value')).toHaveCount(2);
  const select = page.getByRole('combobox', { name: 'Chart metric' });
  const values = await select.locator('option').evaluateAll(options => options.map(option => option.value));
  expect(values).toHaveLength(13);
  const firstValues = { pp_raw: 0, pp_rank: 10000, accuracy: 98.5, level: 100, playcount: 0, ranked_score: 0, total_score: 0, count_rank_ss: 1, count_rank_s: 0, count_rank_a: 0, count300: 0, count100: 0, count50: 0 };
  for (const value of values) {
    await select.selectOption(value);
    await expect.poll(() => page.evaluate(id => {
      const option = window.__echarts.getInstanceById(id).getOption();
      return { inverse: option.yAxis[0].inverse, lengths: option.series.map(series => series.data.length), first: option.series[0].data[0][1] };
    }, id)).toEqual({ inverse: value === 'pp_rank', lengths: [2000, 2000], first: firstValues[value] });
  }
  await leaveChart(page, id);
  await page.getByRole('button', { name: 'Remove one', exact: true }).click();
  await addPlayer(page, 'one');
  expect(await page.evaluate(() => window.__calls.length)).toBe(3);
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await expect(page.getByText('Connection verified', { exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Contact', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Andrew Crawford' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('link', { name: 'Contact', exact: true })).toHaveAttribute('aria-current', 'page');
  await page.getByRole('link', { name: 'Players', exact: true }).click();
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Andrew Crawford' })).toBeVisible();
  await page.goForward();
  await expect(page.getByRole('heading', { name: 'Better together.' })).toBeVisible();
  expect(errors).toEqual([]);
});

test('Contact motion and late clipboard completion leave no background work after navigation', async ({ page }) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => {
    window.__copyTimers = 0;
    const timeout = window.setTimeout.bind(window);
    window.setTimeout = (callback, delay, ...args) => {
      if (delay === 2200) window.__copyTimers++;
      return timeout(callback, delay, ...args);
    };
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: () => new Promise(resolve => { window.__finishCopy = resolve; }) } });
  });
  await page.goto('/');
  let baseline;
  for (let cycle = 0; cycle < 20; cycle++) {
    await page.getByRole('link', { name: 'Contact', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Andrew Crawford' })).toBeVisible();
    await page.mouse.move(800, 300);
    await page.mouse.move(400, 500);
    if (cycle === 0) await page.getByRole('button', { name: 'acrawford69 on Discord', exact: true }).click();
    await page.getByRole('link', { name: 'Players', exact: true }).click();
    await expect.poll(() => page.evaluate(() => window.__resources().frames)).toBe(0);
    const resources = await page.evaluate(() => window.__resources());
    expect(resources.observers).toBe(0);
    if (cycle === 0) baseline = resources;
    else expect(resources).toEqual(baseline);
  }
  await page.evaluate(() => window.__finishCopy());
  expect(await page.evaluate(() => window.__copyTimers)).toBe(0);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.getByRole('link', { name: 'Contact', exact: true }).click();
  await page.mouse.move(800, 300);
  expect(await page.evaluate(() => window.__resources().frames)).toBe(0);
  expect(errors).toEqual([]);
});

test('queued resize and font callbacks are harmless after chart teardown', async ({ page }) => {
  test.setTimeout(20_000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => {
    window.__queuedResizes = [];
    const Resize = window.ResizeObserver;
    window.ResizeObserver = class extends Resize {
      constructor(callback) { super(callback); window.__queuedResizes.push(callback); }
    };
    Object.defineProperty(document.fonts, 'ready', { value: new Promise(resolve => { window.__releaseFonts = resolve; }) });
  });
  await page.goto('/');
  const id = await openChart(page);
  const bounds = await page.locator('canvas').boundingBox();
  await page.mouse.move(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
  await leaveChart(page, id);
  await page.evaluate(() => {
    window.__releaseFonts();
    for (const callback of window.__queuedResizes.splice(0)) callback([]);
  });
  expect(errors).toEqual([]);
});
