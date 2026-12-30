---
title: Set up Blood Browser with BrowserThing
description: Start a separate Blood Browser worker, run a Playwright script and switch back to Chromium.
---

Run the same Playwright script with Blood Browser and Chromium on one
machine. BrowserThing keeps both browsers running. Add `?pool=blood` to
the connection URL to select Blood. Leave it off to use Chromium.

You can use any language that Playwright supports, including JavaScript,
TypeScript, Python, Java and C#. If you already have a Playwright
script, you can skip the JavaScript example in step 3.

:::caution[Experimental. Use only pages you control.]
Blood has [no security sandbox or independent security audit](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
Use a disposable machine without secrets. Only run trusted scripts and
pages, including all resources they load. Pages can reach the BrowserThing
server and [services on the Docker host](https://docs.docker.com/engine/network/port-publishing/#gateway-modes).
:::

## 1. Start the two workers

You need Linux x86-64 with AVX2, Git, curl and Docker with Compose.
Use a machine with port 8080 free. If you already run
BrowserThing, leave that deployment alone and use a separate test machine.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
docker compose -f docker-compose.blood.yaml up -d --build --wait
```

The [experiment configuration](https://github.com/mbroton/browserthing/blob/main/docker-compose.blood.yaml)
starts PostgreSQL, a server and two workers. The server listens on
`127.0.0.1:8080` without authentication. The workers use an internal Docker
network and cannot fetch public sites.

The standard worker image does not include Blood. The build downloads
Blood 0.1.13 for the separate worker and checks the archive’s SHA-256 digest.

## 2. Check that Blood is ready

```sh
docker compose -f docker-compose.blood.yaml logs worker-blood
curl -fsS http://127.0.0.1:8080/v1/capacity
```

Look for `blood-browser 0.1.13` in the worker log. The capacity response should
show a worker in the `blood` pool and one in the `default` pool.
Both report `chromium` because both use Playwright’s Chromium connection
protocol. If a pool is missing, wait a few seconds and check again.

## 3. Run the JavaScript example

Only this example requires Node.js 20 or later and npm. From the
repository root, install the matching Playwright client.

```sh
npm ci --prefix scripts/bench
```

Save this as `scripts/bench/try-blood.mjs`. It opens a page, clicks a
button and checks the result without sending any requests to a website.

```js
import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const browser = await chromium.connect('ws://127.0.0.1:8080/?pool=blood');
try {
  const page = await browser.newPage();
  await page.setContent('<button onclick="this.textContent=6*7">Calculate</button>');
  await page.click('button');
  assert.equal(await page.textContent('button'), '42');
  console.log('Calculation passed');
} finally {
  await browser.close();
}
```

Run the script from the repository root.

```sh
node scripts/bench/try-blood.mjs
```

You should see `Calculation passed`. Remove `?pool=blood` from the URL
and run the script again to check the same result with Chromium.

## 4. Try your own task

Use [Playwright’s Chromium client](/browserthing/docs/connect/) in your
language to connect to `ws://127.0.0.1:8080/?pool=blood`. If you already
connect to BrowserThing, change the URL.
The client and worker must use the same Playwright major and minor versions.

To try a local page with the JavaScript example, save it as `page.html`
where you run Node.js. Include any styles and scripts in the HTML. Replace the example’s
`page.setContent()` line with these two lines and update the checks to
match your page.

```js
const { readFile } = await import('node:fs/promises');
await page.setContent(await readFile('page.html', 'utf8'));
```

### Worker settings

The [Blood image](https://github.com/mbroton/browserthing/blob/main/worker/Dockerfile.blood)
sets `BROWSER_TYPE=blood` and `POOL=blood`. Keep Blood in a dedicated
[worker pool](/browserthing/docs/scaling/#worker-pools). If that pool is
busy, BrowserThing queues the request. It never falls back to the default pool.
Any valid API key can select any pool.

Keep `HEADLESS=true` and `BLOCK_PRIVATE_NETWORKS=false`. Leave `BROWSER_ARGS`
unset. Blood cannot use Chromium’s private network guard.

## 5. Stop the experiment

From the repository root, remove the test containers and their database.

```sh
docker compose -f docker-compose.blood.yaml down -v
```

[See how Blood compared with Chromium in our Playwright tests](/browserthing/docs/blood-browser/).
