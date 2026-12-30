import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { quantile, summarize } from '../lib.js';

const file = process.argv[2];
const data = readFileSync(file);
const rows = (file.endsWith('.gz') ? gunzipSync(data) : data).toString().trim().split('\n').map(JSON.parse);
const runs = [1, 2, 3];
const tasks = ['inline', 'stock', 'report', 'docs'];
const sizes = [1, 5];
const pairs = new Map();
const counters = rows.filter(row => row.service);
const batches = rows.filter(row => row.sessions);
const invalid = new Set();
let docsAssets;
let failures = 0;
assert.equal(rows.length, 534);
assert.equal(counters.length, 6);
assert.equal(batches.length, 528);

const workers = new Map();
for (const service of ['worker', 'worker-blood']) {
  const samples = counters.filter(row => row.service === service);
  assert.deepEqual(samples.map(row => row.run), runs);
  assert.ok(samples.every(row => row.restarts === 0 && row.oomKills === 0 && row.peakBytes > 0 && row.cpuUs > 0));
  workers.set(service, samples);
}

for (const batch of batches) {
  const { run, round, task, size, pool, ms, sessions } = batch;
  assert.ok(runs.includes(run) && tasks.includes(task) && sizes.includes(size));
  assert.ok(Number.isInteger(round) && round >= 0 && round <= 10);
  assert.ok(['default', 'blood'].includes(pool) && ms > 0);
  assert.deepEqual(sessions.map(s => s.id), [13, 78, 24, 56, 89].slice(0, size));
  for (const s of sessions) {
    if (s.failure || s.closeFailure || s.errors.length) {
      invalid.add(task + '/' + size);
      failures++;
      console.log('Failed session', { run, round, task, size, pool, ...s });
      continue;
    }
    assert.ok(0 <= s.connected && s.connected <= s.opened && s.opened <= s.checked &&
      s.checked <= s.closed && s.closed <= ms);
    const counts = s.responses;
    if (task !== 'inline') assert.equal(counts['document:200'], 1);
    if (['stock', 'report'].includes(task)) assert.equal(counts['fetch:200'], 1);
    if (task === 'stock') assert.equal(counts['script:200'], 1);
    if (task === 'docs') {
      assert.ok(counts['stylesheet:200'] >= 4 && counts['script:200'] >= 7);
      assert.ok(counts['font:200'] >= 2 && counts['image:200'] >= 1);
      assert.ok(s.assets.some(path => path.includes('/ui-core.')));
      docsAssets ??= s.assets;
      assert.deepEqual(s.assets, docsAssets, 'Different docs resources');
    }
  }
  const key = [run, round, task, size].join('/');
  if (!pairs.has(key)) pairs.set(key, { run, round, task, size, first: pool });
  const pair = pairs.get(key);
  assert.equal(pair[pool], undefined, 'Duplicate pool in ' + key);
  pair[pool] = ms;
}

assert.equal(pairs.size, 264);
console.log(`${batches.flatMap(b => b.sessions).length} sessions including warmup, ${failures} with errors`);
const fixed = value => value.toFixed(2);
console.log('Batch ms: task, concurrency, Chromium p50/p95, Blood p50/p95, paired delta p50 [p25,p75], Blood faster, median deltas by run');
for (const task of tasks) {
  for (const size of sizes) {
    if (invalid.has(task + '/' + size)) {
      console.log(task, size, 'Timing withheld for both pools because a session failed');
      continue;
    }
    const group = [...pairs.values()].filter(p => p.round && p.task === task && p.size === size);
    const chrome = summarize(group.map(p => p.default));
    const blood = summarize(group.map(p => p.blood));
    const delta = p => p.default - p.blood;
    const differences = group.map(delta).sort((a, b) => a - b);
    const byRun = runs.map(run => {
      const sample = group.filter(p => p.run === run);
      assert.equal(sample.filter(p => p.first === 'blood').length, 5);
      return fixed(summarize(sample.map(delta)).p50);
    });
    const [q1, median, q3] = [0.25, 0.5, 0.75].map(q => fixed(quantile(differences, q)));
    console.log(task, size, [chrome, blood].map(s => fixed(s.p50) + '/' + fixed(s.p95)).join(' '),
      `${median} [${q1},${q3}]`, differences.filter(d => d > 0).length, byRun.join(','));
  }
}
for (const [service, samples] of workers) {
  console.log(service, 'peak MiB', samples.map(s => fixed(s.peakBytes / 2 ** 20)),
    'CPU seconds', samples.map(s => fixed(s.cpuUs / 1e6)));
}
