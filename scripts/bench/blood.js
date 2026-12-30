import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';
import { chromium } from 'playwright';
import { summarize, waitForWorkers } from './lib.js';

const endpoint = pool => `ws://127.0.0.1:8080/?pool=${pool}`;

const catalog = `<!doctype html>
  <input id="filter"><button>Find</button><ul></ul>
  <script>
    const products = Array.from({ length: 100 }, (_, id) => 'Product ' + id);
    function show(items) {
      document.querySelector('ul').innerHTML = items.map(name => '<li>' + name + '</li>').join('');
    }
    show(products);
    document.querySelector('button').onclick = () =>
      show(products.filter(name => name === document.querySelector('#filter').value));
  </script>`;

function workerMiB(service) {
  const stat = execFileSync('docker', [
    'compose', '-f', 'docker-compose.blood.yaml', 'exec', '-T', service,
    'cat', '/sys/fs/cgroup/memory.stat',
  ], { encoding: 'utf8' });
  const fields = Object.fromEntries(stat.trim().split('\n').map(line => line.split(' ')));
  const mib = (Number(fields.anon) + Number(fields.shmem)) / 1024 ** 2;
  assert.ok(Number.isFinite(mib), 'Worker memory measurements require cgroup v2');
  return mib;
}

async function batch(pool, service) {
  const clients = [];
  try {
    const start = performance.now();
    const results = await Promise.allSettled([13, 78, 24, 56, 89].map(async id => {
      const browser = await chromium.connect(endpoint(pool), { timeout: 10000 });
      clients.push(browser);
      const page = await browser.newPage();
      await page.setContent(catalog);
      const items = page.locator('li');
      assert.equal(await items.count(), 100);
      await page.fill('#filter', `Product ${id}`);
      await page.click('button');
      assert.deepEqual(await items.allTextContents(), [`Product ${id}`]);
    }));
    for (const result of results) {
      if (result.status === 'rejected') throw result.reason;
    }
    const ms = performance.now() - start;
    await sleep(350);
    return { ms, mib: workerMiB(service) };
  } finally {
    await Promise.allSettled(clients.map(browser => browser.close()));
  }
}

const pools = [
  { pool: 'default', service: 'worker', samples: [] },
  { pool: 'blood', service: 'worker-blood', samples: [] },
];
await Promise.all(pools.map(({ pool }) => waitForWorkers(endpoint(pool), 1, 5)));
for (let round = 0; round < 30; round++) {
  for (const { pool, service, samples } of pools) {
    const sample = await batch(pool, service);
    samples.push(sample);
    console.log(JSON.stringify({ round: round + 1, pool, ...sample }));
  }
  pools.reverse();
}
for (const { pool, samples } of pools) {
  const time = summarize(samples.map(s => s.ms));
  const memory = summarize(samples.map(s => s.mib));
  console.log(`${pool}: median ${time.p50.toFixed(1)} ms, p95 ${time.p95.toFixed(1)} ms, median ${memory.p50.toFixed(1)} MiB`);
}
