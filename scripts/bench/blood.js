import assert from 'node:assert/strict';
import { setTimeout as sleep } from 'node:timers/promises';
import { chromium } from 'playwright';
import { waitForWorkers, withDeadline } from './lib.js';
import { live } from './blood/live.js';
import { local } from './blood/local.js';

const online = process.argv[2] === '--live';
const run = online ? 1 : Number(process.argv[2]);
assert.ok(online || [1, 2, 3].includes(run), 'Supply run 1, 2, 3 or --live');
const tasks = online ? live : local;
const pools = ['default', 'blood'];
const endpoint = pool => `ws://127.0.0.1:8080/?pool=${pool}`;
const elapsed = start => Math.round((performance.now() - start) * 10) / 10;
const message = error => error.message.split('\n')[0].slice(0, 180);

async function session(pool, task, id) {
  const start = performance.now();
  const result = { id, responses: {}, errors: [] };
  let browser;
  try {
    browser = await chromium.connect(endpoint(pool), { timeout: 10000 });
    result.connected = elapsed(start);
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    result.opened = elapsed(start);
    page.setDefaultTimeout(online ? 12000 : 5000);
    page.on('response', r => {
      const key = r.request().resourceType() + ':' + r.status();
      result.responses[key] = (result.responses[key] ?? 0) + 1;
      if (r.status() >= 400) result.errors.push(`${r.status()} ${r.url().split('?')[0]}`);
    });
    page.on('requestfailed', r => result.errors.push(`${r.failure().errorText} ${r.url().split('?')[0]}`));
    page.on('pageerror', error => result.errors.push(message(error)));
    result.assets = await withDeadline(tasks[task](page, id), online ? 30000 : 12000, task);
    result.checked = elapsed(start);
  } catch (error) {
    result.failure = message(error);
  } finally {
    if (browser) {
      try {
        await withDeadline(browser.close(), 5000, 'close');
      } catch (error) {
        result.closeFailure = message(error);
      }
    }
    result.closed = elapsed(start);
  }
  return result;
}

const cases = Object.keys(tasks).flatMap(task => (online ? [1] : [1, 5]).map(size => ({ task, size })));
for (let round = online ? 1 : 0; round <= (online ? 2 : 10); round++) {
  for (const { task, size } of cases) {
    const order = (round + Object.keys(tasks).indexOf(task) + run) % 2 ? pools : [...pools].reverse();
    for (const pool of order) {
      await waitForWorkers(endpoint(pool), 1, size);
      const start = performance.now();
      const sessions = await Promise.all([13, 78, 24, 56, 89].slice(0, size).map(id => session(pool, task, id)));
      const ms = elapsed(start);
      console.log(JSON.stringify({ run, round, task, size, pool, ms, sessions }));
      if (sessions.some(s => s.failure || s.closeFailure || (!online && s.errors.length))) process.exitCode = 1;
      if (online) await sleep(2500);
    }
  }
  cases.push(cases.shift());
}
