---
title: Blood Browser vs. Chromium
description: Five parallel Playwright tasks took 35–65% less time with Blood Browser on one test machine. See where it helped and when to stick with Chromium.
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

With five Playwright tasks running in parallel, **Blood Browser cut median
completion time by 35–65%** across four local tests. The biggest gains came
from filtering products and processing orders in the browser.

[BrowserThing](/browserthing/docs/) keeps browsers running so your Playwright
scripts can connect without launching a new browser each time. We ran the
same scripts against Chromium and [Blood Browser](https://github.com/context-dot-dev/blood-browser),
an experimental browser that runs without a visible window.

## Where did we save time?

The percentages show how much less time Blood took than Chromium, from
the first connection until the last session closed.

| Task | One session | Five in parallel |
| --- | ---: | ---: |
| Filter 100 products | 50% | **65%** |
| Process 10,000 orders | 51% | **65%** |
| Switch themes on our [Scaling guide](/browserthing/docs/scaling/) | 38% | **61%** |
| Check stock | 14% | **35%** |

The smallest gain came when both browsers had to wait 200 ms for a
stock API. Blood saved 40 ms on one check. For five checks in parallel,
the median fell from **454 ms to 295 ms**.

Across three runs on one machine, the Blood worker also used **66% less CPU
time** and **38% less peak memory**. Those figures compare median totals
and peaks for the entire worker container, including startup and warmup.

[See the raw results and repeat the tests](https://github.com/mbroton/browserthing/tree/1add7a74a5dc00615b8a1aa10a8f0632c8e83db2/scripts/bench/blood).

## Would we switch?

For short JavaScript jobs on pages you control, Blood is worth testing.
For checks that must match what Chrome users see, keep Chromium.

On public demo sites, Blood finished first on both visits to a to-do app.
Chromium finished first on both visits to a bookstore. All 16 visits
across four pages passed our checks, but only four had no recorded
resource errors. A script can read the right price even when a page
has failed to load other resources.

:::caution[Trusted pages only]
Blood has [no security sandbox or independent security audit](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
Use trusted clients, pages and scripts on a disposable machine without
secrets. Pages can reach the BrowserThing server and services on the
[Docker host](https://docs.docker.com/engine/network/port-publishing/#gateway-modes).
:::

<details>
<summary>How we measured the difference</summary>

We compared 30 pairs of runs per task and batch size, alternating which
browser went first. Both browsers were already running. All 240 pairs
passed, and Blood finished sooner in every pair. We calculated the
percentage reduction from each browser’s median time.

We also repeated the tests with the same container image for both browsers.
Blood finished sooner in all 180 pairs for the product, order and stock
checks. Two Chromium sessions timed out waiting for the search box on
the Scaling guide, so we excluded that page from this second comparison.

The public tests used a separate restricted network. Two visits per
browser per page cannot separate network delays from browser performance.
On follow-up visits to the bookstore, Blood downloaded two formats of
the same icon font. Chromium downloaded one.

</details>

<details>
<summary>Try Blood locally with Playwright</summary>

Use Linux x86-64 with AVX2, Docker Compose and Node.js 20 or later.
The experiment starts a local server without authentication and two
workers on an internal network without public internet access.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
npm ci --prefix scripts/bench
docker compose -f docker-compose.blood.yaml up -d --build --wait
```

Save this as `scripts/bench/try-blood.mjs` and run `node scripts/bench/try-blood.mjs` from the repository root. Remove `?pool=blood` to run on Chromium.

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

Check the Blood version, then remove the test containers and their database.

```sh
docker compose -f docker-compose.blood.yaml logs worker-blood
docker compose -f docker-compose.blood.yaml down -v
```

The [separate worker image](https://github.com/mbroton/browserthing/blob/main/worker/Dockerfile.blood)
sets `BROWSER_TYPE=blood` and `POOL=blood`. It requires headless mode,
no extra browser arguments and `BLOCK_PRIVATE_NETWORKS=false`.
Keep Blood in its own non-default [pool](/browserthing/docs/scaling/#worker-pools).
Any valid API key can select any pool.

</details>
