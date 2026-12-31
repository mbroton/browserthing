<p align="center">
  <img src="website/public/browserthing-icon.svg" alt="BrowserThing" width="44" height="44" />
</p>

<h1 align="center">BrowserThing</h1>

<p align="center">
  <strong>Stop launching a browser for every Playwright task.</strong><br/>
  A self-hosted browser pool for <a href="https://playwright.dev/">Playwright</a>. Keep browsers warm on separate workers, give every session a clean context, and recycle browsers automatically.
</p>

<p align="center">
  <a href="https://github.com/mbroton/browserthing/actions/workflows/ci.yml"><img src="https://github.com/mbroton/browserthing/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/mbroton/browserthing?color=blue" alt="Apache-2.0 License"></a>
</p>

<p align="center">
  <a href="https://mbroton.github.io/browserthing/">Website</a> &nbsp;&middot;&nbsp;
  <a href="https://mbroton.github.io/browserthing/docs/">Docs</a> &nbsp;&middot;&nbsp;
  <a href="#quick-start">Quick Start</a> &nbsp;&middot;&nbsp;
  <a href="#benchmarks">Benchmarks</a> &nbsp;&middot;&nbsp;
  <a href="#experimental-blood-browser-vs-chromium">Blood Browser Experiment</a>
</p>

<br/>

https://github.com/user-attachments/assets/085562e2-127d-4206-a24e-a3ca8cee7dd4

---

Keep your Playwright code in your application. One line changes:

```diff
- const browser = await chromium.launch();
+ const browser = await chromium.connect('ws://localhost:8080');
```

Short browser jobs — screenshots, PDFs, link previews, scraping, agent checks — pay a heavy CPU and latency tax when every task launches a fresh browser. Keeping one browser alive forever has the opposite problem: memory grows and state drifts.

**BrowserThing** sits in the middle. Workers keep Chromium, Firefox, or WebKit warm on separate machines, serve concurrent sessions in isolated browser contexts, clean up when connections close, and transparently replace each browser after a configurable number of sessions (`50` by default). Need more capacity or a different browser setup? Add workers or route traffic to a dedicated [worker pool](https://mbroton.github.io/browserthing/docs/scaling/#worker-pools) with `?pool=<name>`.

## Why a pool

- **Standard Playwright, any language.** Connect from Node.js, Python, Java, or .NET over one WebSocket endpoint. Supports Chromium, Firefox, and WebKit.
- **Warm browsers, clean contexts.** Skip cold browser startup on every task while keeping cookies and storage separated per session.
- **Zero-downtime browser recycling.** After `MAX_LIFETIME_SESSIONS` (default `50`), a worker starts a fresh browser for new sessions while open sessions finish on the old one.
- **Version-matched routing & queuing.** Clients automatically route to workers matching their Playwright `major.minor` version, and wait in an admission queue instead of failing during spikes.
- **Keep browsers off app servers.** Run workers on separate hosts and scale them independently. Self-hosted under Apache-2.0.

See [Compare with your own setup](https://mbroton.github.io/browserthing/docs/own-setup/) if you are weighing BrowserThing against an in-process pool or raw `launchServer()` containers.

## Benchmarks

Two separate measurements — browser reuse (shown in the film) and an experimental engine swap:

### Warm browser reuse vs. new browser per connection *(shown in the film)*

On an AWS `m8i.xlarge` (4 vCPUs, 16 GB), reusing a warm browser on one BrowserThing worker vs. launching a new browser per connection on Browserless `2.56.0` (session reuse not enabled) for a short page-read task:

| Measurement | BrowserThing | Browserless `2.56.0` |
| --- | ---: | ---: |
| Get a browser, open a page, read it | **51 ms** | 217 ms |
| CPU time per task | **0.09 s** | 0.70 s |
| 1,000 tasks, 5 at a time | **26 s** | 154 s |

Real pages add network and rendering time; see the [full benchmark methodology](https://mbroton.github.io/browserthing/docs/benchmarks/) or measure your own workload with [`scripts/bench/`](scripts/bench/README.md).

### Experimental: Blood Browser vs. Chromium

Using BrowserThing's worker pools (`?pool=blood`), we ran the same Playwright scripts against warm Chromium and experimental [Blood Browser](https://github.com/context-dot-dev/blood-browser) (`v0.1.13`) workers across four local tasks on one machine:

- **35–65% less elapsed time** with five parallel sessions (14–51% for single sessions; all 240 alternating pairs passed).
- **66% less CPU time** and **38% less peak memory** across full worker runs.

Blood is promising for short JavaScript jobs on pages you control; keep **Chromium** whenever output must match what Chrome users see (public demo tests were mixed).

> [!CAUTION]
> **Trusted pages only.** Blood Browser `v0.1.13` has [no security sandbox or independent security audit](https://github.com/context-dot-dev/blood-browser/blob/v0.1.13/SECURITY.md). Run it only with trusted scripts and pages on a disposable machine without secrets.

See the [full Blood Browser results](https://mbroton.github.io/browserthing/docs/blood-browser/), inspect the [raw data](https://github.com/mbroton/browserthing/tree/1add7a74a5dc00615b8a1aa10a8f0632c8e83db2/scripts/bench/blood), or [try the side-by-side Docker demo](#try-the-blood-browser-experiment-optional) below.

## Quick start

Requires Docker with the Compose plugin, `curl`, and Node.js 20+.

### 1. Start the service

```bash
# Download the Compose file and Chromium's seccomp profile
curl -fsSLO https://raw.githubusercontent.com/mbroton/browserthing/main/docker-compose.yaml
curl -fsSL --create-dirs -o worker/seccomp_profile.json \
  https://raw.githubusercontent.com/mbroton/browserthing/main/worker/seccomp_profile.json

# Start the server and create your first API key (required before workers/clients connect)
docker compose up -d --wait server
export BROWSERTHING_API_KEY=$(docker compose exec -T server server apikey create --name quickstart)

# Hand the key to the worker and bring up the full stack
echo "WORKER_API_KEY=$BROWSERTHING_API_KEY" >> .env
docker compose up -d
```

### 2. Install Playwright

Release `v0.10.3` runs Playwright **`1.65.2`** (client and worker `major.minor` versions must match):

```bash
npm init -y && npm pkg set type=module
npm install playwright@1.65.2
```

### 3. Run a task

Save as `screenshot.js` and run `node screenshot.js` in the same shell:

```js
import { chromium } from 'playwright';

const browser = await chromium.connect('ws://localhost:8080', {
  headers: { Authorization: `Bearer ${process.env.BROWSERTHING_API_KEY}` },
});
try {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto('https://example.com');
  await page.screenshot({ path: 'preview.png', fullPage: true });
} finally {
  await browser.close();
}
```

`preview.png` is saved locally while the browser runs on the worker. Scale capacity anytime (default `MAX_SLOTS=5` sessions per worker):

```bash
docker compose up -d --scale worker=5    # 25 concurrent session slots
```

<details>
<summary>More client examples: Python, Firefox / WebKit / pools, and REST API</summary>

#### Python

```bash
python -m pip install playwright==1.65.2
```

```python
import asyncio
import os
from playwright.async_api import async_playwright

async def main():
    async with async_playwright() as p:
        browser = await p.chromium.connect(
            "ws://localhost:8080",
            headers={"Authorization": f"Bearer {os.environ['BROWSERTHING_API_KEY']}"},
        )
        try:
            context = await browser.new_context()
            page = await context.new_page()
            await page.goto("https://example.com")
            await page.screenshot(path="preview.png", full_page=True)
        finally:
            await browser.close()

asyncio.run(main())
```

#### Firefox, WebKit, and worker pools

Run a worker with `BROWSER_TYPE=firefox` or `BROWSER_TYPE=webkit` (see [`docker-compose.local.yaml`](docker-compose.local.yaml) for a three-browser stack) or isolate a workload with `POOL=<name>`:

```js
import { chromium, firefox } from 'playwright';

// Select browser type
const ff = await firefox.connect('ws://localhost:8080/?browser=firefox', {
  headers: { Authorization: `Bearer ${process.env.BROWSERTHING_API_KEY}` },
});

// Select a dedicated worker pool (exact match, no fallback)
const longJob = await chromium.connect('ws://localhost:8080/?pool=long', {
  headers: { Authorization: `Bearer ${process.env.BROWSERTHING_API_KEY}` },
});
```

#### REST control plane

```bash
AUTH="Authorization: Bearer $BROWSERTHING_API_KEY"

curl -fsS -H "$AUTH" http://localhost:8080/v1/capacity   # slots per pool/browser and queue depth
curl -fsS -H "$AUTH" http://localhost:8080/v1/workers    # registered workers

# Reserve a session and attach by ID at ws://localhost:8080/sessions/<id>
curl -fsS -H "$AUTH" -X POST http://localhost:8080/v1/sessions \
  -H 'Content-Type: application/json' \
  -d '{"browser": "chromium", "playwright_version": "1.65.2"}'

curl -fsS -H "$AUTH" http://localhost:8080/v1/sessions/<id>           # inspect
curl -fsS -H "$AUTH" -X DELETE http://localhost:8080/v1/sessions/<id> # terminate
```

See the full [API reference](https://mbroton.github.io/browserthing/docs/api/) and [`server/openapi.yaml`](server/openapi.yaml).

</details>

## Try the Blood Browser experiment *(optional)*

Test Blood Browser (`v0.1.13`) and Chromium side by side in Docker without building from source or installing Playwright locally.

> [!CAUTION]
> Requires Linux x86-64 with AVX2 and port `8080` free. Run in an empty directory separate from any existing BrowserThing deployment, on a disposable machine without secrets. This demo runs without auth on `127.0.0.1:8080` on an internal Docker network (workers cannot fetch public sites). Only run trusted scripts and trusted pages.

```bash
mkdir blood-demo && cd blood-demo
curl -fsSLO https://mbroton.github.io/browserthing/downloads/docker-compose.blood.yaml
curl -fsSLO https://raw.githubusercontent.com/mbroton/browserthing/v0.10.3/worker/seccomp_profile.json
docker compose -f docker-compose.blood.yaml up -d --wait
docker compose -f docker-compose.blood.yaml exec -T worker-blood node blood-demo.mjs
```

Expected output:

```text
Blood Browser passed (6 × 7 = 42)
Chromium passed (6 × 7 = 42)
```

Connect your own Playwright `1.65.x` script to either engine by swapping the URL (`ws://127.0.0.1:8080/?pool=blood` vs. `ws://127.0.0.1:8080/`), then clean up with `docker compose -f docker-compose.blood.yaml down -v`. See the [Blood Browser setup guide](https://mbroton.github.io/browserthing/docs/blood-browser-setup/) for source builds and worker settings.

## Architecture

```mermaid
flowchart TD
    Client[("Your application: Playwright code")] -->|WebSocket| Server

    subgraph BrowserThing
        direction LR
        Server["Go control-plane server"] -->|"sessions, workers, API keys"| PostgreSQL[("PostgreSQL")]
        Server <-->|"WebSocket relay"| Workers
        Workers -->|"register / heartbeat (HTTP)"| Server

        subgraph Workers ["Worker pools"]
            direction LR
            W1("Chromium worker")
            W2("Firefox / WebKit")
            W3("Dedicated pool")
        end
    end
```

- **Server (`server/`):** Single Go binary that authenticates API keys, matches clients to workers by pool, browser, and Playwright `major.minor` version, queues excess requests (`MAX_QUEUE_SIZE=100`, `QUEUE_WAIT_TIMEOUT=30s` per replica), relays WebSocket traffic, and serves the REST API.
- **Workers (`worker/`):** Containers built on the official Playwright image. Each runs one warm browser serving up to `MAX_SLOTS` (default `5`) concurrent sessions in separate browser contexts.
- **Recycling:** After `MAX_LIFETIME_SESSIONS` (default `50`), a worker launches a replacement browser in place without restarting the container. New sessions route to the new browser immediately while open sessions drain on the old one (up to `DRAIN_TIMEOUT`: `30s` in Compose, `300s` standalone). Scheduling packs longer-serving workers first so recycles stagger across the fleet.
- **PostgreSQL:** Holds durable state for workers, sessions, and API-key hashes. Dead workers and expired sessions are cleaned up automatically so capacity recovers without manual intervention.

Read the full [Architecture guide](https://mbroton.github.io/browserthing/docs/architecture/).

## Security boundary & limitations

BrowserThing is built for **your own applications and trusted clients**:

- **Trusted clients & transport:** Every valid API key has full access across all pools and sessions. Put the server behind TLS (`https://`/`wss://`) or a private network, and keep PostgreSQL and workers private.
- **Shared browser per worker:** Contexts isolate cookies and storage, not OS processes — `BROWSER_ARGS` apply to the whole worker, and a browser crash ends active sessions on that worker. Use dedicated VMs for hostile-tenant isolation.
- **Untrusted pages:** Standard Chromium workers can set `BLOCK_PRIVATE_NETWORKS=true` to block private, loopback, and metadata IPs (Chromium only; pair with network policies for high-risk workloads).
- **Relay & experimental Blood workers:** Traffic flows through the server for each session's lifetime (a server outage drops active connections). Blood workers have no security sandbox or audit and must only run trusted pages.

See the [Security guide](https://mbroton.github.io/browserthing/docs/security/) and [Playwright's Docker security guidance](https://playwright.dev/docs/docker) for details.

## Deployment & documentation

| Topic | Guide |
| --- | --- |
| Full documentation | [mbroton.github.io/browserthing/docs](https://mbroton.github.io/browserthing/docs/) |
| Production deployment (TLS, Postgres, keys) | [Deployment guide](https://mbroton.github.io/browserthing/docs/deployment/) |
| Multi-host scaling, `MAX_SLOTS`, worker pools | [Scaling guide](https://mbroton.github.io/browserthing/docs/scaling/) · [`worker/README.md`](worker/README.md) |
| Server & worker configuration | [Configuration reference](https://mbroton.github.io/browserthing/docs/configuration/) · [`server/README.md`](server/README.md) |
| REST API & WebSocket routes | [API reference](https://mbroton.github.io/browserthing/docs/api/) · [`server/openapi.yaml`](server/openapi.yaml) |
| Troubleshooting & upgrades | [Troubleshooting](https://mbroton.github.io/browserthing/docs/troubleshooting/) · [Upgrading](https://mbroton.github.io/browserthing/docs/upgrading/) |

## Contributing & license

Bug reports and ideas are welcome — open an [issue](https://github.com/mbroton/browserthing/issues). For code changes, please start with an issue so we can align on the approach first.

Licensed under [Apache-2.0](LICENSE).
