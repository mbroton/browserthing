# Check the Blood Browser results

Start at the repository root. You can check the recorded numbers with Node.js
alone. You do not need Docker, a browser or network access.

```sh
(cd scripts/bench/blood/results && sha256sum -c SHA256SUMS)
node scripts/bench/blood/summary.js scripts/bench/blood/results/local.jsonl.gz
node scripts/bench/blood/summary.js scripts/bench/blood/results/matched.jsonl.gz
cat scripts/bench/blood/results/live.jsonl
```

[Raw observations](results/) include warmups. Each JSON line is one batch
or one worker's counters. A pair has the same `run`, `round`, `task` and
`size`, with one row per pool. Rows are in execution order. To check a
result independently, this example uses only the Python standard library.

```sh
python3 - <<'PY'
import gzip, json, statistics
with gzip.open('scripts/bench/blood/results/local.jsonl.gz') as f:
    rows = [json.loads(line) for line in f]
for task in ('inline', 'stock', 'report', 'docs'):
    for size in (1, 5):
        times = {(r['run'], r['round'], r['pool']): r['ms'] for r in rows
                 if r.get('task') == task and r['size'] == size and r['round']}
        pairs = [(times[i, j, 'default'], times[i, j, 'blood'])
                 for i in range(1, 4) for j in range(1, 11)]
        assert all(not (s.get('failure') or s.get('closeFailure') or s['errors'])
                   for r in rows if r.get('task') == task and r['size'] == size
                   for s in r['sessions'])
        medians = [*map(statistics.median, zip(*pairs)), statistics.median(c - b for c, b in pairs)]
        print(task, size, *(round(x, 2) for x in medians))
PY
```

The last three columns are the Chromium median, the Blood median and the
median of the paired differences, in milliseconds. These two ways to
calculate a difference can give different answers.

## Results and failures

In the standard run, both pools passed all 792 sessions each, including
warmups. Blood finished sooner in all 240 measured pairs.

A [separate replay](results/independent.jsonl.gz) ran the same driver
on a fresh standard stack on the same host. All 528 sessions passed.
Blood finished sooner in all 80 measured pairs. For five stock checks
the medians were 447.6 ms for Chromium and 294.0 ms for Blood. We kept
this replay separate. It has one run and no worker counters. To check
it with the Python example, use `independent.jsonl.gz` and replace
`range(1, 4)` with `range(1, 2)`.

In the matched run, Blood passed 792 of 792 sessions. Chromium passed
790 of 792. Two docs checks timed out after five seconds while waiting
for the search input. Both recorded six script responses. The cause is
unknown. Run 1 failed at size 1 and run 3 at size 5, both in round 9.
The runner exited with status 1 after all three runs. We kept both
attempts and withheld both docs comparisons. Blood finished sooner in
all 180 measured pairs for the other three jobs. We chose the rule to
withhold the entire case after observing a timeout.

An earlier version stopped after checking only the linked scripts and
styles, fonts and theme. Some Chromium sessions had six script responses
and others had seven. We replaced those preliminary measurements with
full runs that wait for the lazy search input and compare asset paths.

## Repeat the local runs

Blood lacks a [security sandbox](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
Use a disposable Linux x86-64 system with AVX2, no secrets, a free loopback
port 8080, Node.js 22.12 or later, Docker Compose v2 and cgroup v2 with
`memory.peak`. The server runs without authentication. Install dependencies
and build the site first. Both workers then use an internal Docker network.

Use a fresh clone for the recorded source revision. It fixes the site
source as well as the benchmark code. We ran the local driver at
`cb4747f`. The checkout below adds the revised summary that reports failed
cases separately. The live probes used the earlier driver at `9b2b292`.
The article and result files came later.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
git fetch origin pull/183/head
git switch --detach cd202d79b6812af402307d255d1b68e7b974d86f
npm ci --prefix scripts/bench
npm ci --prefix website
npm run build --prefix website
sh scripts/bench/blood/run.sh > local.jsonl
node scripts/bench/blood/summary.js local.jsonl
sh scripts/bench/blood/run.sh --matched > matched.jsonl
node scripts/bench/blood/summary.js matched.jsonl
```

Run one configuration at a time. The runner creates three fresh Compose
stacks in sequence and removes their volumes. Keep other clients off the
server. If any step fails, keep the output and inspect the errors. Do not
drop failed attempts or combine partial runs.

## What counts as a pass?

| Task | Required result |
| --- | --- |
| Inline | Load 100 items with `setContent`, filter and check the one remaining name. |
| Stock | Load a page and its external script, enter a product ID, click and verify the exact stock after a 200 ms API delay. |
| Report | Fetch 10,000 orders, filter by store, sort and check the count, sum and maximum. |
| Docs | Open the built Scaling guide, verify the heading, wait for the lazy search input and fonts, check linked scripts and styles, then select dark and light themes and verify each change. |

The [driver](../blood.js) records cumulative session times from the start
of each connection through connect, page creation, checks and close.
`ms` measures wall time from before starting the batch through the last
close. It includes the relay and a fresh browser context for each session.
It excludes worker startup and the wait for an idle worker with enough
slots. A batch of five is one observation. Never treat its five sessions
as independent samples.

Each run starts with one warmup pair per case (round 0). Ten measured
rounds follow. Case order rotates each round. Each pool goes first five
times per case per run. Both pools reuse a browser with lifetime recycling
disabled. The ordinary server default is 50 sessions. We kept both good
and bad observations in the logs. The [summary](summary.js) rejects missing
pairs, different docs asset paths, worker container restarts and
out-of-memory kills. After a session or resource error the runner returns
a failure status. The summary lists the errors and withholds both pools'
times for that entire task and batch size, including when a warmup fails. Resource paths show which
responses arrived. They cannot establish identical pixels or browser behavior.

Across three runs each case has 30 measured pairs. The summary uses linear
interpolation at `(n - 1) × q` in the sorted sample. It gives p50 and p95
for each pool, the median and middle 50% of paired differences (Chromium
minus Blood), how often Blood finished first, and median differences for
each run. A positive difference favors Blood. The quartiles describe
variation. With 30 pairs and only three fresh starts, p95 is descriptive.
Order and background load can change the size of the difference.

## Environment on 30 December 2026

- One shared AMD Ryzen 5 5600 host, six cores, 12 threads, 30 GiB RAM,
  Ubuntu 26.04.1, Linux 7.0.0-48-generic. No CPU pinning or OS cache flush.
- Node.js 22.23.4 on the host, Docker 29.1.3, Compose 2.40.3+ds1-0ubuntu1.
  [Resolved image digests](results/images.txt) identify the versions used.
  Tags can move. To use the same versions, substitute the second column
  for the first in the relevant Dockerfiles and Compose files before building.
- Playwright 1.65.2, bundled Chromium headless shell 159.0.8154.6 and Blood
  0.1.13. The [Blood build](../../../worker/Dockerfile.blood) verifies the
  compressed release. The executable SHA-256 was
  `ae42ceb9ec3f8aca049c466fe900d99f8f6269aeba15025d3bc3f96bde982a93`.
  The built Scaling HTML SHA-256 was
  `e297e7a4bc6107fe0ba6e3263cea90aa29c53bdd3a6f9ea578a1d29a0559f188`.
- Each worker had two CPUs, 1 GiB RAM and five slots. The regular comparison
  uses the [experiment images](../../../docker-compose.blood.yaml). Chromium
  ran on the Playwright image with Node 26.14.0. Blood ran on Debian slim
  with Node 24.24.0 and a memory-backed `/tmp`. The [matched run](matched.yaml)
  uses the Playwright image, Node 26.14.0 and memory-backed `/tmp` for both.
  It mounts the same Blood executable read-only. Chromium retains its
  sandbox and larger shared memory allocation. Blood retains its read-only
  filesystem and restricted capabilities. These are worker comparisons.
- Each worker served 264 sessions per run including warmups. The counters
  span container startup through the final sample, including idle time,
  health checks, Node and the browser. `memory.peak` includes charged file
  cache and shared memory. `cpu.stat` gives cumulative CPU time in microseconds.
  Neither value describes one page. Shared file cache can affect attribution.

## Optional live HTTPS checks

The local benchmark never visits public pages. The [live overlay](live.yaml)
is a separate compatibility experiment. Public content can change and
execute code. Use only a disposable, isolated test host with no secrets
or access to sensitive networks. Do not expose this setup to other clients.

The overlay needs an unused `172.30.197.0/24` subnet and Docker support
for isolated bridge gateway mode. The workers stay on the internal
network. A [TLS relay](live.conf) forwards connections by server name to
port 443 on three fixed demo hosts. It cannot restrict paths or HTTP
methods. The workers can still reach the unauthenticated control server.
The browsers validate the sites' certificates. Do not disable validation.

Run the following from the same benchmark checkout, with the local stacks
stopped. The optional preflight below repeats the successful certificate
check that preceded the recorded visits.

```sh
(
  set -eu
  export COMPOSE_PROJECT_NAME="bt-probes-$$"
  export COMPOSE_FILE=docker-compose.blood.yaml:scripts/bench/blood/live.yaml
  trap 'docker compose down -v' EXIT
  docker compose up -d --wait --build
  (cd scripts/bench && node --input-type=module <<'JS'
import assert from 'node:assert/strict';
import { chromium } from 'playwright';
import { waitForWorkers } from './lib.js';
const endpoint = 'ws://127.0.0.1:8080/?pool=blood';
await waitForWorkers(endpoint, 1, 1);
const browser = await chromium.connect(endpoint);
try {
  const page = await browser.newPage();
  assert.equal((await page.goto('https://quotes.toscrape.com/js/')).status(), 200);
  assert.equal(await page.locator('.quote').count(), 10);
} finally {
  await browser.close();
}
JS
  )
  node scripts/bench/blood.js --live > live.jsonl
  docker compose logs --no-log-prefix gateway
)
```

All four initial Blood navigations failed with `ERR_CERT_AUTHORITY_INVALID`.
The slim worker lacked CA roots. We copied the CA bundle from the download
stage, rebuilt and ran the preflight. The [recorded visits](results/live.jsonl)
start after that fix. The [relay log](results/gateway.txt) includes the
preflight. It shows TLS server names, TCP session status and bytes received.
A 200 there is a relay status. Check the browser log for HTTP responses.

Each pool visits each page twice, once first and once second. Visits are
serial with a 2.5 second pause after each. [Assertions](live.js) cover the
ten author names on both Quotes pages, the book count and first title
and price, and a completed React to-do that persists across reload.
Inspect `failure` and `closeFailure` for task failures and `errors` for page
or resource errors even when the assertions pass. Two visits cannot
establish a performance ranking. Sites, caches, DNS and network conditions
can all change between visits.
