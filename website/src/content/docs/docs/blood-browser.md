---
title: Running Playwright on Blood Browser
description: Blood Browser finished five local catalog checks in 103 ms. Chromium took 276 ms. Run the same Playwright experiment with BrowserThing.
head:
  - tag: meta
    attrs:
      property: og:image
      content: https://mbroton.github.io/browserthing/blood-browser.png
  - tag: meta
    attrs:
      property: og:image:alt
      content: Median time for five concurrent catalog checks. Blood Browser took 103 ms and Chromium took 276 ms.
---

What happens if you keep the Playwright script, the server and the hardware
the same, but change the browser that does the work?

We gave five simulated shoppers a catalog of 100 products. Each shopper had to find
a different item. A Playwright session typed the product name, clicked
**Find** and checked that the page showed exactly one result with the right
name. We ran all five sessions at once.

With [Blood Browser](https://github.com/context-dot-dev/blood-browser),
the median batch time was **103 ms**. With Chromium, it took **276 ms**.
All 300 searches passed.

:::caution[Experimental. Use only pages you control.]
Blood has no security sandbox and has not had an independent security audit.
Use trusted clients, HTML, scripts and other resources on a disposable system
without secrets. A page can reach services on the worker's network, including
the BrowserThing server. It can also reach services on the Docker host that
listen on [the bridge address or all interfaces](https://docs.docker.com/engine/network/port-publishing/#gateway-modes).
Read the [Blood security policy](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
:::

## One change in the client

BrowserThing keeps browsers running between tasks. Usually a Playwright
client connects to the default pool. We added a second pool with one Blood
worker. To send a task there, we changed the connection URL.

```js
const browser = await chromium.connect('ws://127.0.0.1:8080/?pool=blood');
```

Why does it still say `chromium`? The worker tells Playwright to launch
the Blood executable through `chromium.launchServer()`. The server routes
sessions by pool, browser type and Playwright version. It sees two Chromium
pools. Only the worker knows which executable it started.

Keep a separate pool for each engine. If you mix both in one pool, either
can get the next task. The [pool rules](/browserthing/docs/scaling/#worker-pools)
prevent fallback to another pool. Every API key can select any pool.

## What we measured

We waited for five free slots in each pool. Then we ran 30 batches per
engine and alternated which engine went first.
Each batch opened five new connections through the server and its WebSocket
relay. Both workers reused a browser and replaced it every 50 sessions.

| Measurement | Chromium | Blood Browser |
| --- | ---: | ---: |
| Median time for five searches | 276.3 ms | 102.8 ms |
| 95th percentile for five searches | 346.3 ms | 126.8 ms |
| Median worker memory | 284.4 MiB | 210.4 MiB |

The clock started before the first connection and stopped after the last
result check. It excluded worker startup and closing the connections.
We used `page.setContent()` to load the same small HTML page with inline
JavaScript. There was no remote site to wait for.

We sampled memory 350 ms after the checks, with all five pages still open.
We added the Linux cgroup counters `anon` and `shmem` for each worker,
including Node.js and the browser. The sample excludes most file cache
and does not show peak memory. Blood uses a RAM disk for `/tmp`, so its
temporary files count toward shared memory. Chromium uses the container
filesystem for `/tmp`.

We used an AMD Ryzen 5 5600 host running Linux. Docker limited each worker
to two CPUs and 1 GiB of memory. The run used Playwright 1.65.2, its bundled
Chromium headless shell and Blood Browser 0.1.13. Chromium ran with its
sandbox enabled. Blood has no equivalent protection.

## Where we would use it

Suppose you publish a catalog from a trusted build. Before you deploy,
you want to check hundreds of filters against known product names. The
checks need JavaScript, and you can verify the exact output. This is a good
place to compare Blood with the browser you use today.

Keep Chromium for tests that must match what Chrome users see. Do not send
arbitrary URLs, user uploads or login sessions to Blood. A small local test
cannot predict how many sessions your host can run or how a complex app
will behave. Check the results on your own pages before you compare speed.

## Run the experiment

Use Linux x86-64 with AVX2, Docker Compose, cgroup v2 and Node.js 20 or
later. Start from the [source repository](https://github.com/mbroton/browserthing).
The standard worker image does not include Blood.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
npm ci --prefix scripts/bench
docker compose -f docker-compose.blood.yaml up -d --build --wait
node scripts/bench/blood.js
```

The [benchmark script](https://github.com/mbroton/browserthing/blob/main/scripts/bench/blood.js)
prints each sample and a summary. The local server listens on
`127.0.0.1:8080` with authentication disabled. Both workers share an
internal Docker network with the server and cannot fetch public sites.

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
