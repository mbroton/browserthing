---
title: Set up Blood Browser with BrowserThing
description: Run the same Playwright task with Blood Browser and Chromium using Docker Compose. No local build or client installation is needed for the demo.
---

Try Blood Browser and Chromium side by side with Docker Compose. The demo
runs a Playwright script inside a container. You can then connect your own
script in any language Playwright supports, including JavaScript, TypeScript,
Python, Java and C#.

:::caution[Experimental. Use only pages you control.]
Blood has [no security sandbox or independent security audit](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md).
Use a disposable machine without secrets. Only run trusted scripts and
pages, including all resources they load. Pages can reach the BrowserThing
server and [services on the Docker host](https://docs.docker.com/engine/network/port-publishing/#gateway-modes).
:::

## 1. Start the two workers

Use a Linux x86-64 machine with AVX2, Docker Compose, curl and port 8080
free. Keep the experiment separate from any existing BrowserThing deployment.

In an empty directory, download the Compose file and Chromium’s sandbox
profile. Then start the service.

```sh
curl -fsSLO https://mbroton.github.io/browserthing/downloads/docker-compose.blood.yaml
curl -fsSLO https://raw.githubusercontent.com/mbroton/browserthing/v0.10.3/worker/seccomp_profile.json
docker compose -f docker-compose.blood.yaml up -d --wait
```

The example pairs BrowserThing 0.10.3 with the separate
`ghcr.io/mbroton/browserthing/worker-blood:0.1.0` image. It includes
Blood Browser 0.1.13. The standard worker image does not include Blood.

The server listens on `127.0.0.1:8080` without authentication. Both workers
use an internal Docker network and cannot fetch public sites.

<details>
<summary>Build from source if you cannot pull the Blood image</summary>

Use these commands in a separate directory in place of step 1. You need Git.
The [Blood build](https://github.com/mbroton/browserthing/blob/main/worker/Dockerfile.blood)
checks the SHA-256 digests of the browser archive and its license notices.

```sh
git clone https://github.com/mbroton/browserthing.git
cd browserthing
docker compose -f docker-compose.blood.yaml up -d --build --wait
```

</details>

## 2. Run the demo

```sh
docker compose -f docker-compose.blood.yaml exec -T worker-blood node blood-demo.mjs
```

The script clicks a button on a local page and checks the result in each
browser. You should see both lines.

```text
Blood Browser passed (6 × 7 = 42)
Chromium passed (6 × 7 = 42)
```

<details>
<summary>Check which workers are connected</summary>

```sh
docker compose -f docker-compose.blood.yaml logs worker-blood
curl -fsS http://127.0.0.1:8080/v1/capacity
```

Look for `blood-browser 0.1.13` in the worker log. The capacity response
should show one worker in the `blood` pool and one in the `default` pool.
Both report `chromium` because both use Playwright’s Chromium connection
protocol.

</details>

## 3. Try your own script

Use [Playwright’s Chromium client](/browserthing/docs/connect/) in your
language. The prebuilt workers require Playwright 1.65.x. Choose the
browser with the WebSocket URL.

| Browser | Connection URL |
| --- | --- |
| Blood Browser | `ws://127.0.0.1:8080/?pool=blood` |
| Chromium | `ws://127.0.0.1:8080/` |

For example, in JavaScript, replace `chromium.launch()` with this call.

```js
const browser = await chromium.connect('ws://127.0.0.1:8080/?pool=blood');
```

To test a local page, use `page.setContent()` with self-contained HTML.
The [demo script](https://github.com/mbroton/browserthing/blob/main/worker/scripts/blood-demo.mjs)
shows how to run the same check in both browsers.

### Worker settings

The Blood image sets `BROWSER_TYPE=blood` and `POOL=blood`. Keep Blood in
a dedicated [worker pool](/browserthing/docs/scaling/#worker-pools). If that
pool is busy, BrowserThing queues the request. It never falls back to the
default pool. Any valid API key can select any pool.

Keep `HEADLESS=true` and `BLOCK_PRIVATE_NETWORKS=false`. Leave `BROWSER_ARGS`
unset. Blood cannot use Chromium’s private network guard.

## 4. Stop the experiment

From the same directory, remove the test containers and their database.

```sh
docker compose -f docker-compose.blood.yaml down -v
```

[See how Blood compared with Chromium in our Playwright tests](/browserthing/docs/blood-browser/).
