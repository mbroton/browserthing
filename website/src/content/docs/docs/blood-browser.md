---
title: Running Playwright on Blood Browser
description: We compared Blood Browser and Chromium on four local Playwright jobs and four public demo pages. Check the timings, resource errors and raw results.
head:
  - tag: meta
    attrs:
      property: og:image
      content: https://mbroton.github.io/browserthing/blood-browser.png
  - tag: meta
    attrs:
      property: og:image:alt
      content: Median time for five parallel stock checks on a local site. Chromium took 454 ms and Blood took 295 ms.
---

If a stock check spends 200 ms waiting for an API, how much time can a
different browser save?

We built a small store that always takes 200 ms to answer. We asked
Playwright to enter a product ID, click **Check stock** and verify the
product name and quantity. With five customers at once, the median time
until all five sessions closed was **454 ms with Chromium** and
**295 ms with [Blood Browser](https://github.com/context-dot-dev/blood-browser)**.

Blood finished sooner on all four local jobs we tested. On public demo
pages, the results went both ways. Some pages passed our checks even
though the browser could not load all their resources.

:::caution[Experimental. Use only pages you control.]
Blood has no security sandbox and has not had an independent security audit.
Use trusted clients, HTML, scripts and other resources on a disposable system
without secrets. A page can reach services on the worker's network, including
the BrowserThing server. It can also reach services on the Docker host that
listen on [the bridge address or all interfaces](https://docs.docker.com/engine/network/port-publishing/#gateway-modes).
Read the [Blood security policy](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
:::

## One change in the client

BrowserThing keeps browsers running between jobs. We gave Blood its own
worker pool. To send a job there, we changed the connection URL.

```js
const browser = await chromium.connect('ws://127.0.0.1:8080/?pool=blood');
```

Why does it still say `chromium`? The worker launches the Blood executable
through Playwright's `chromium.launchServer()`. The server routes sessions by
pool, browser type and Playwright version. It sees two Chromium pools.
Only the worker knows which executable it started.

Keep a separate pool for each engine. If you mix both in one pool, either
can get the next job. The [pool rules](/browserthing/docs/scaling/#worker-pools)
prevent fallback to another pool. Every API key can select any pool.

## Four jobs on one machine

Each cell gives the median batch time in milliseconds, rounded to the
nearest millisecond. The first number is for **one session**. The second
is for **five sessions running together**.

| Job | Chromium | Blood |
| --- | ---: | ---: |
| Catalog | 103 / 289 | 51 / 101 |
| Stock | 292 / 454 | 252 / 295 |
| Report | 108 / 278 | 53 / 97 |
| Docs | 152 / 793 | 94 / 310 |

The catalog used inline HTML and JavaScript to filter 100 items. The
stock check loaded a separate script and called the delayed API. The
report downloaded 10,000 orders, selected one store and checked the count,
total and largest order. The last job opened the built [Scaling guide](/browserthing/docs/scaling/),
waited for search and fonts, then switched the theme twice.

The API delay explains why a faster browser can make little difference
to a single stock check. Both browsers have to wait for the service.
The catalog has no such delay. It measures mostly what it costs to open
a page and interact with a small DOM.

### What we checked

We timed each batch from the first connection through the last close.
We excluded worker startup and capacity checks. Each session got a fresh
context. We disabled the usual browser replacement after 50 sessions.
Each job and batch size got 30 pairs across three fresh stacks. Each
browser went first in half the pairs. The observed gap varied with
order. For one catalog check, the median gap was
63 ms when Chromium ran first and 43 ms when Blood ran first.

In an early run, nine Chromium sessions finished the docs task with six
script responses instead of seven. We changed the test to wait for the
search input and reran both configurations. All 396 docs
sessions in the standard comparison recorded the same 15 resource paths.
Across all four jobs, both pools passed every check. Blood finished
sooner in 240 of 240 measured pairs. A separate run on a fresh stack on
the same host gave the same result in 80 more pairs. We kept those
measurements separate from the table.

Docker limited each worker to two CPUs and 1 GiB on one AMD Ryzen 5 5600
host. We used Playwright 1.65.2, its bundled Chromium headless shell and
Blood 0.1.13. The worker images use different versions of Node.js. We
repeated the experiment with both browsers on the same Playwright image,
Node version and memory-backed temporary storage. Blood still finished
sooner in all 180 pairs for the catalog, stock and report jobs. For five
stock checks, the medians were 452 ms with Chromium and 302 ms with Blood.

Two Chromium docs sessions timed out while waiting for search, one at
each batch size. We kept both failures in the data and withheld both
docs comparisons for this second configuration. We do not know why the
timeouts occurred. Chromium ran with its sandbox enabled. Blood has no equivalent protection.

Across the three standard runs, the Chromium worker used 51 CPU seconds
per run and peaked at 458–466 MiB. The Blood worker used 17–18 CPU
seconds and peaked at 284–286 MiB. These are whole-container totals and
peaks. They include startup, warmups, idle time and the worker process.
The memory figures include file cache. They cannot tell you how much
memory another tab will need.

[Check the raw data and repeat the experiment](https://github.com/mbroton/browserthing/tree/034e7272e46a58a4eb7dfd97c54a7a2e8b354998/scripts/bench/blood).
The files include the warmups, session timings, asset paths, recorded errors
and worker counters. The analysis shows the spread of paired differences,
the median for each run and the 95th percentiles. Treat those percentiles
as estimates from small samples.

## What happened on live sites?

Our first four Blood visits failed certificate validation. The slim image
lacked trusted CA roots. We added the CA bundle to the image and kept
certificate checks enabled. We then made two visits per browser to each
page through a relay limited to three demo hosts. Here are both times in
milliseconds, in visit order.

| Page | Chromium | Blood |
| --- | ---: | ---: |
| [Quotes](https://quotes.toscrape.com/) | 744.4, 708.1 | 703.7, 721.0 |
| [Quotes with JavaScript](https://quotes.toscrape.com/js/) | 855.4, 801.4 | 808.5, 830.3 |
| [Books](https://books.toscrape.com/) | 1133.4, 936.5 | 1405.2, 1432.7 |
| [React TodoMVC](https://demo.playwright.dev/todomvc/) | 392.7, 379.6 | 312.2, 307.8 |

Both browsers passed all eight tasks. **Only two visits per browser had
no recorded errors.** Those were the TodoMVC visits, where we added a
task, marked it complete and checked that it stayed complete after reload.

The restricted network blocked Google Fonts on both Quotes pages. We
could still read the ten expected authors. Both browsers blocked an HTTP
jQuery script on Books, and Blood recorded two font responses where
Chromium recorded one. Both found 20 books and returned the right first
title and price. Passing these checks says little about how the pages
looked. Two visits and changing network conditions cannot tell us which
browser is faster on the web.

## Where we would use it

Try Blood on a trusted build when you have many short JavaScript jobs
with exact answers you can verify. Compare a sample against Chromium
before you move a batch. Keep Chromium for checks that must match what
Chrome users see. Do not send arbitrary URLs, user uploads or login
sessions to Blood. These tests do not measure production throughput.

## Try it locally

Use Linux x86-64 with AVX2, Docker Compose and Node.js 20 or later.
The standard worker image does not include Blood.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
npm ci --prefix scripts/bench
docker compose -f docker-compose.blood.yaml up -d --build --wait
```

The local server listens on `127.0.0.1:8080` with authentication disabled.
Both workers share an internal Docker network with the server and cannot
fetch public sites in this setup.

To try a different check, save this as `scripts/bench/try-blood.mjs`
and run `node scripts/bench/try-blood.mjs` from the repository root.
Remove `?pool=blood` to run it on Chromium.

```js
import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const browser = await chromium.connect('ws://127.0.0.1:8080/?pool=blood');
try {
  const page = await browser.newPage();
  await page.setContent('<button onclick="this.textContent=6*7">Calculate</button>');
  await page.click('button');
  assert.equal(await page.textContent('button'), '42');
} finally {
  await browser.close();
}
```

The [Blood image](https://github.com/mbroton/browserthing/blob/main/worker/Dockerfile.blood)
checks the binary's SHA-256 digest during the build. It sets
`BROWSER_TYPE=blood` and `POOL=blood`. The worker refuses the default pool,
headed mode, extra browser arguments and `BLOCK_PRIVATE_NETWORKS=true`.
The Chromium proxy guard and sandbox do not protect Blood.

Check the worker log for the engine version. Then remove the experiment
and its local database.

```sh
docker compose -f docker-compose.blood.yaml logs worker-blood
docker compose -f docker-compose.blood.yaml down -v
```
