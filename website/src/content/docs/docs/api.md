---
title: API reference
description: Inspect capacity and workers, create sessions, and attach Playwright clients by session ID.
---

BrowserThing provides a REST control plane and WebSocket connections for
Playwright. The examples use a local server and read the API key from
`BROWSERTHING_API_KEY`.

The full request and response schemas are in the
[v{{release}} OpenAPI document](https://github.com/mbroton/browserthing/blob/v{{release}}/server/openapi.yaml).
WebSocket routes are documented separately below.

## Capacity and workers

| Method and path | Purpose |
| --- | --- |
| `GET /v1/capacity` | Read capacity and free slots per pool and browser, and queue depth. |
| `GET /v1/workers` | List worker records. |
| `GET /healthz` | Check process health without authentication. |
| `GET /readyz` | Check database readiness without authentication. |

```sh
curl -fsS -H "Authorization: Bearer $BROWSERTHING_API_KEY" http://localhost:8080/v1/capacity
curl -fsS -H "Authorization: Bearer $BROWSERTHING_API_KEY" http://localhost:8080/v1/workers
```

For one idle Chromium worker with five slots, `GET /v1/capacity` returns
`200 OK` with these values:

```json
{
  "browsers": [
    {
      "pool": "default",
      "browser": "chromium",
      "workers": 1,
      "max_slots": 5,
      "active_sessions": 0,
      "available_slots": 5
    }
  ],
  "totals": {
    "workers": 1,
    "max_slots": 5,
    "active_sessions": 0,
    "available_slots": 5
  },
  "queued": 0,
  "max_queue_size": 100
}
```

The `browsers` array has one entry for each pool and browser type. Workers that
do not set `POOL` are in the pool named `default`. The `totals` add all pools
together. The `queued` value belongs to the server replica that handles the
request. It is not a sum across replicas.

## Create and attach a session

`POST /v1/sessions` reserves a session. Supply the browser type and the client's
Playwright version so the server can select a matching worker:

```sh
curl -fsS http://localhost:8080/v1/sessions \
  -H "Authorization: Bearer $BROWSERTHING_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"browser":"chromium","playwright_version":"{{playwright}}"}'
```

To use a [worker pool](/browserthing/docs/scaling/#worker-pools), add
`"pool":"<name>"`. Without it, the session uses the pool named `default`.

Success returns `201 Created` and a session object. These are selected fields
from an example response; IDs differ for each session:

```json
{
  "id": "6fb174a2-4dc3-4c29-a33c-20f3b05da4bd",
  "pool": "default",
  "browser": "chromium",
  "playwright_version": "{{playwright}}",
  "mode": "default",
  "status": "pending",
  "started_at": null,
  "connect_metadata": {}
}
```

Attach before the pending session expires (30 seconds by default). This complete
example creates the session and uses its returned ID immediately. It needs
Node.js 20 or later and the matching client:

```sh
npm install playwright@{{playwright}}
```

Save this as `create-session.mjs`. Set `BROWSERTHING_URL` for a remote server and
`BROWSERTHING_API_KEY` to your API key. The key is used for both the
REST request and the WebSocket connection.

```js
import { chromium } from 'playwright';

const server = process.env.BROWSERTHING_URL || 'http://localhost:8080';
const key = process.env.BROWSERTHING_API_KEY;
const headers = key ? { Authorization: `Bearer ${key}` } : {};

const response = await fetch(new URL('/v1/sessions', server), {
  method: 'POST',
  headers: { ...headers, 'Content-Type': 'application/json' },
  body: JSON.stringify({ browser: 'chromium', playwright_version: '{{playwright}}' }),
});
if (!response.ok) {
  throw new Error(`Create session: HTTP ${response.status}: ${await response.text()}`);
}

const session = await response.json();
const endpoint = new URL(`/sessions/${session.id}`, server);
endpoint.protocol = endpoint.protocol === 'https:' ? 'wss:' : 'ws:';

const browser = await chromium.connect(endpoint.href, { headers });
try {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto('https://example.com');
  await page.screenshot({ path: 'preview.png', fullPage: true });
} finally {
  await browser.close();
}
```

Run `node create-session.mjs`. It saves `preview.png` on the client machine.

This attaches to a pending session. It does not resume a session after its
connection has closed. The connecting client's major and minor version must
match the session's worker.

If two clients try to attach to the same session, only one can start it.
The other client can cancel its attempt without closing the active connection.

## Inspect or terminate a session

| Method and path | Purpose |
| --- | --- |
| `POST /v1/sessions` | Create a pending session. |
| `GET /v1/sessions/{id}` | Read one session record. |
| `DELETE /v1/sessions/{id}` | Complete a pending or running session. |

```sh
curl -fsS -H "Authorization: Bearer $BROWSERTHING_API_KEY" http://localhost:8080/v1/sessions/SESSION_ID
curl -fsS -X DELETE -H "Authorization: Bearer $BROWSERTHING_API_KEY" http://localhost:8080/v1/sessions/SESSION_ID
```

`GET` returns `200 OK` with the session object. A successful `DELETE` returns
`204 No Content` with no response body. An unknown ID returns `404 Not Found`.

For a `pending` session, `DELETE` marks the session `completed` and frees its
worker slot immediately. For a `running` session, the relay notices deletion on
its next heartbeat, closes both WebSocket peers with code `1001`, and then marks
the session `completed` and frees its worker slot. The relay checks for deletion
every `SESSION_HEARTBEAT_INTERVAL` (10 seconds by default).

During a [rolling upgrade](/browserthing/docs/upgrading/#rolling-server-upgrades),
an older server can still free a slot before the connection closes.

## WebSocket routes

```text
GET /?browser=chromium&pool=<name>
  -> create session -> select worker -> relay Playwright traffic

GET /sessions/{id}
  -> attach to pending session -> relay Playwright traffic
```

Both routes accept `Authorization: Bearer pwd_...` or `?token=pwd_...`. The first
route uses `DEFAULT_BROWSER_TYPE` when `browser` is omitted. Supported browser
types are `chromium`, `firefox`, and `webkit`. The first route uses the pool
named `default` when `pool` is omitted. An unknown browser type or an invalid
pool name returns `400 Bad Request`. An attach to `/sessions/{id}` uses the
pool of the session.

The relay forwards `User-Agent` and `x-playwright-*` headers to workers, plus
its own `x-pwd-session-id`. It does not forward client authorization, cookies,
or query tokens to the worker. If the names and values of the forwarded client
headers exceed 16 KiB in total, the relay returns `431` before it connects to
the worker. Allow space for the other handshake headers. The worker and
browser apply their limits to the full handshake.

## Error responses

REST errors include an HTTP status and a JSON body with details. For example,
requesting `mode: dedicated` returns `422 Unprocessable Entity` with these fields:

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "dedicated mode is not available yet"
}
```

Use `curl -sS -i` to see both the status and error body. `curl -f` hides the body
on errors. Failed WebSocket connections return their error before the upgrade;
their JSON bodies contain a `message` field. See [HTTP errors](/browserthing/docs/troubleshooting/#http-errors)
for causes and next actions.

## API keys

Manage keys with the server CLI:

```sh
docker compose exec server server apikey create --name client
docker compose exec server server apikey list
docker compose exec server server apikey revoke --id KEY_ID
```

All valid keys have full access, to all pools. Worker registration and lifecycle
routes under `/internal/workers` are for the worker protocol; their schemas are
also included in OpenAPI.
