---
title: Running Playwright on Blood Browser
description: We compared Blood Browser and Chromium inside BrowserThing on four local Playwright jobs and four public demo pages. See the timings, resource errors and raw results.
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

We built a pretend online store and deliberately added a 200 ms delay to its stock API. Then we sent a short [Playwright](https://playwright.dev/) script to enter a product ID, click **Check stock**, and read back the item name and count.

For one simulated customer, switching from Chromium to Blood Browser saved **40 ms**. With five customers at once, the whole group finished **159 ms** sooner even though the API still paused 200 ms on every call.

Playwright lets you write code that clicks buttons and reads pages in a browser. Launching a fresh browser for every short task takes time. **BrowserThing** is a service you run yourself. It keeps browsers running and connects your script to an available one. We call the container that runs the browser a *worker*.

Alongside Chromium, we tested **[Blood Browser](https://github.com/context-dot-dev/blood-browser)**, an experimental headless browser that runs pages without a visible window and speaks Chromium's protocol. Blood finished sooner on all four local jobs. On four public demo pages, results went both ways and most visits logged resource errors even when our checks passed.

:::caution[Experimental. Use only pages you control.]
Blood has no security sandbox and no independent security audit. Run it only with trusted pages, scripts, and clients on a disposable machine without secrets. Loaded pages can reach the worker network, the BrowserThing server, and Docker host services on [the bridge address or all interfaces](https://docs.docker.com/engine/network/port-publishing/#gateway-modes). Read the [Blood security policy](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
:::

## Four local jobs

We timed four jobs on the same machine, both alone and in parallel batches of five on one worker.

- **Product filter.** Renders 100 items from inline HTML and JavaScript, searches for one item, and checks that one match remains.
- **Stock check.** Loads the pretend store, calls the 200 ms stock endpoint, and verifies the item name and count.
- **Order report.** Fetches 10,000 orders as JSON, filters and sorts them in the page, and checks the count, sum, and largest order.
- **Scaling guide.** Opens a local copy of BrowserThing's own [Scaling guide](/browserthing/docs/scaling/), verifies the heading, waits for the lazy-loaded search box and fonts, confirms every linked script and stylesheet returned HTTP 200, and toggles dark and light themes.

We ran each combination 30 times on each browser across three fresh setups on the same machine. We paired each Chromium run with a Blood run and took turns going first. Both browsers passed every check. Blood took less time in all 240 pairs.

We started the clock just before the first connection and stopped it when the last session closed. The browsers were already running. The table shows the median time for the whole batch, rounded to the nearest millisecond.

| Job | Batch | Chromium | Blood |
| --- | ---: | ---: | ---: |
| Product filter | 1 | 103 ms | 51 ms |
| Product filter | 5 | 289 ms | 101 ms |
| Stock check | 1 | 292 ms | 252 ms |
| Stock check | 5 | 454 ms | 295 ms |
| Order report | 1 | 108 ms | 53 ms |
| Order report | 5 | 278 ms | 97 ms |
| Scaling guide | 1 | 152 ms | 94 ms |
| Scaling guide | 5 | 793 ms | 310 ms |

For a single stock check, the store’s 200 ms delay accounted for most of the time in both browsers. For five checks, the store still waited just as long on each request, but the gap between browsers grew from 40 ms to 159 ms.

The two workers normally use different container images. To see how much that mattered, we repeated the tests with the same Playwright image, Node.js version and temporary storage for both. Blood still won all 180 pairs on the first three jobs (302 ms vs 452 ms for five stock checks).

Two Chromium sessions timed out waiting for the Scaling guide's search box, one at each batch size. We kept both failures in the logs and left that page out of this second comparison.

We saved the [benchmark code, raw results and reproduction steps](https://github.com/mbroton/browserthing/tree/1add7a74a5dc00615b8a1aa10a8f0632c8e83db2/scripts/bench/blood) at the revision used for analysis.

## Four public demo pages

To test real HTTPS pages, we routed both workers through a restricted relay to static [Quotes](https://quotes.toscrape.com/), [Quotes with JavaScript](https://quotes.toscrape.com/js/), the [Books](https://books.toscrape.com/) catalog, and the [React TodoMVC](https://demo.playwright.dev/todomvc/) to-do page.

Could the mixed results just be network delays? Each browser visited each page only twice. The network and the remote server could both affect the time, but we did not measure either separately from the work the browser did.

Total times also hide what happened inside a visit. In the first round on Quotes with JavaScript, Blood finished 46.9 ms ahead overall, yet it had opened the blank page 65.7 ms sooner before public navigation began. Chromium then loaded the page and checked the ten author names 20 ms faster. On the second visit, Chromium had the head start and finished first.

On Books, Blood opened the blank page sooner both times. Loading the catalog and checking the books then took Blood 287 ms longer on the first visit and 511 ms longer on the second.

One clue came from the star ratings. The site offers the same icon font in several formats. On follow-up visits, Chromium went straight to the WOFF file. Blood downloaded the older EOT file first, then requested the same WOFF file as Chromium. The extra request took about 120 ms.

There was a bigger difference earlier. On both follow-up visits, Blood started its first font request about 490 ms later than Chromium did, measured from the start of navigation. We could see when the delay occurred, but the logs could not tell us why.

If you control the page, check the order of the sources in your CSS `@font-face` rule. On a local test page, putting WOFF first removed the extra request in Blood. Chromium still made one request.

All 16 visits passed our application checks, including keeping a completed item across a reload on the to-do page. Only 4 visits had zero resource errors, all on React TodoMVC. Our restricted network blocked Google Fonts on both Quotes pages. On Books, both browsers blocked a script served over insecure HTTP. Both still found 20 books and read the correct title and price for the first one.

## Where Blood fits

Blood fits trusted internal jobs running short JavaScript tasks with answers your code checks automatically. Test a sample of your own workload against Chromium first.

Keep Chromium for visual checks and anything that must match Chrome. Never send untrusted URLs, uploads or login sessions to Blood. These small single-host batches do not measure sustained production throughput.

## One URL change and local setup

BrowserThing groups workers into named pools. Putting Blood in a `blood` pool lets Playwright select it with one URL change, `ws://127.0.0.1:8080/?pool=blood`. Your code still calls `chromium.connect()`, while the worker starts Blood in place of Chromium.

Keep Chromium and Blood in separate pools. BrowserThing's [worker pool rules](/browserthing/docs/scaling/#worker-pools) require an exact match with no fallback, keeping Chromium traffic off Blood. The [Blood worker image](https://github.com/mbroton/browserthing/blob/main/worker/Dockerfile.blood) checks the release SHA-256 digest during build and refuses to start in the default pool, in headed mode, with extra `BROWSER_ARGS`, or with `BLOCK_PRIVATE_NETWORKS=true`. Pools only route traffic, and any valid API key can pick any pool.

To try it locally, you need Linux x86-64 with AVX2, Docker Compose, and Node.js 20+. This starts an unauthenticated server on `127.0.0.1:8080` with an internal worker network blocking public sites.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
npm ci --prefix scripts/bench
docker compose -f docker-compose.blood.yaml up -d --build --wait
```

Save this as `scripts/bench/try-blood.mjs` and run `node scripts/bench/try-blood.mjs` from the repo root. Drop `?pool=blood` to run on Chromium.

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

Check the worker log for the Blood version, then tear down the containers and volume.

```sh
docker compose -f docker-compose.blood.yaml logs worker-blood
docker compose -f docker-compose.blood.yaml down -v
```
