# Control plane server

The BrowserThing server connects your application's Playwright code to an
available browser worker. Applications use one endpoint to send browser commands
and receive results while workers run the browsers.

The server uses these environment variables:

- `DATABASE_URL` is required. It is the PostgreSQL connection string.
  The supplied Compose file uses PostgreSQL 18. For an external database,
  [check the PostgreSQL version and TLS settings](../website/src/content/docs/docs/upgrading.md#check-an-external-postgresql-database)
  before upgrading.
  Budget `pool_max_conns + 1` PostgreSQL backends per replica for the hijacked
  capacity-listener connection.
- `LISTEN_ADDR` is optional. Its default value is `:8080`.
- `WORKER_HEARTBEAT_TTL` controls when an available worker becomes stalled.
  Its default is `30s`.
- `SESSION_HEARTBEAT_TTL` controls when a pending or running session expires.
  Its default is `30s`.
- `SESSION_HEARTBEAT_INTERVAL` controls how often a live relay renews its
  session. Its default is `10s`. It must be less than
  `SESSION_HEARTBEAT_TTL`.
- `PENDING_SESSION_TTL` limits how long a claimed session can stay pending.
  Its default is `30s`.
- `STALLED_WORKER_TTL` controls when an idle stalled worker row is removed.
  Its default is `10m`.
- `RESCUER_INTERVAL` controls the base interval between rescuer sweeps. Its
  default is `5s`; each interval has ±20% jitter.
- `MAX_QUEUE_SIZE` limits the admission queue on each server replica, for all
  pools together. Its default is `100`; `0` disables queueing.
- `QUEUE_WAIT_TIMEOUT` limits how long a request can wait in this replica's
  admission queue. Its default is `30s`.
- `MAX_LIFETIME_SESSIONS` drains a worker after this many claims. Its default
  is `50`; `0` disables recycling.
- `DEFAULT_BROWSER_TYPE` selects the browser for `GET /` when the client does
  not set `?browser=`. Its default is `chromium`. Valid values are `chromium`,
  `firefox`, and `webkit`.
- `WORKER_DIAL_TIMEOUT` is the total time limit for a worker WebSocket dial,
  including retries after a network failure.
  Its default is `10s`. It must be less than the `15s` session reconciliation
  grace, or the server refuses to start.
- `RELAY_WRITE_TIMEOUT` limits each relay write. Its default is `30s`.
- `RELAY_PING_INTERVAL` controls how often the relay pings each peer. Its
  default is `20s`. It must be less than `RELAY_PONG_TIMEOUT`.
- `RELAY_PONG_TIMEOUT` controls how long a relay can receive no data or pong.
  Its default is `60s`.
- `SHUTDOWN_GRACE_PERIOD` gives active relays time to finish after shutdown
  starts. Its default is `20s`. The server then closes each remaining relay
  with WebSocket code `1001`.
- `MAX_SESSION_DURATION` limits how long a client can stay connected to a
  session. Its default is `0`, which disables the limit. When the limit
  expires, the relay closes both peers with WebSocket code `1008` and the
  reason `session exceeded MAX_SESSION_DURATION (<value>)`, then marks the
  session `completed`. Each replica applies the limit to the relays it owns.

The admission queue is in memory and belongs to one server replica. The
`queued` capacity field reports only that replica's queue depth. Database
notifications wake queues on all replicas, and a one-second polling fallback
keeps admission working while a notification listener reconnects.

Requests for the same pool, browser, and Playwright major.minor version get
slots in arrival order. A new request waits behind earlier requests, even when a
slot is free. Requests for other pools, browsers, or versions wait in separate
lines, so they do not block each other. Replicas do not share an order.

A session goes only to workers in its pool. A worker sets its pool with
`POOL=<name>`, and a client selects it with `?pool=<name>` or the `pool` field
of `POST /v1/sessions`. Without a value, both use the pool named `default`.
There is no fallback to another pool, also when the server moves a session
after a failed worker dial. A pool is routing, not access control: every API
key can use every pool.

A request also waits when no registered worker serves its pool, browser, and
Playwright major.minor version, so a worker that is still starting can take
it. If the wait times out, the `503` message names the requested pool, browser,
and version and lists the registered workers, for example
`session queue wait timed out: no worker serves chromium with Playwright 1.63 in pool default;
registered workers: chromium 1.64.1 in pool default`.

The `serve` command applies database migrations before it starts the HTTP
server. API key commands open the database but do not apply migrations.

## WebSocket data plane

The WebSocket routes are not part of the OpenAPI document.

```text
GET /?browser=chromium&pool=<name>&token=pwd_...
    -> claim a worker and create a session
    -> start the session
    -> dial the worker
    -> upgrade the client

GET /sessions/{id}?token=pwd_...
    -> load a pending session
    -> start the session
    -> dial its worker
    -> upgrade the client
```

Both routes also accept `Authorization: Bearer pwd_...`. The query token is
for stock Playwright clients that cannot set an authorization header. Request
logs contain only the URL path and never contain the query string.

The optional `browser` value is `chromium`, `firefox`, or `webkit`. The
optional `pool` value has 1 to 63 lowercase letters, digits, and hyphens, and
starts and ends with a letter or digit. An invalid value returns `400`. A client
user agent such as `Playwright/1.62.1` selects a worker whose version starts
with `1.62.`. An explicit attach rejects a client with a different major or
minor version.

The relay forwards `User-Agent` and `x-playwright-*` request headers to the
worker. It does not forward authorization, cookies, or query tokens. It also
sends `x-pwd-session-id` with the session UUID.

The relay streams each message through a fixed buffer. Relay memory use is
bounded, but the relay deliberately has no per-message size limit. The
worker's WebSocket payload limit is the backstop. This design replaces a
relay read limit, which would reject messages before the worker can apply its
own limit.

`DELETE /v1/sessions/{id}` completes a `pending` session immediately and frees
its worker slot. For a `running` session, it marks the session for termination.
The relay owner sees the change on its next session heartbeat, closes both
WebSocket peers with code `1001`, and then completes the session and frees its
worker slot. The maximum normal detection delay is one
`SESSION_HEARTBEAT_INTERVAL`.

You can upgrade server replicas one at a time. The server that starts the
relay sets `sessions.termination_requested` to `false`. A delete request sets
it to `true`. An older relay leaves the field `NULL` and only checks the
session status, so the server marks that session `completed` immediately.
Until all replicas are updated, an older relay or a delete request handled
by an older server can still free the slot before the connection closes.

Manage API keys with the `apikey` command:

```text
server apikey create --name deployment
server apikey list
server apikey revoke --id <uuid>
```

All valid API keys have equal trust. Any valid key can read or delete any
session. Per-key session scope is planned for a later phase.

## Authentication

Every route except `/healthz` and `/readyz` requires a bearer token. A server
with zero active API keys refuses these requests with `401` and logs how to
create a key at startup.

Set `AUTH_DISABLED=true` to turn off authentication for local development.
Every client that can reach the server then has full access, and the server
logs a warning at startup.
