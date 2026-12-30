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
      content: Blood vs. Chromium in four local Playwright tests. Five parallel sessions took 35–65% less time. Across full runs, Blood used 66% less CPU time and 38% less peak memory.
---

With five Playwright tasks running in parallel, **Blood Browser cut median
completion time by 35–65%** across four local tests on one machine.

[BrowserThing](/browserthing/docs/) keeps browsers running so your Playwright
scripts can connect without launching a new browser each time. We ran the
same scripts against Chromium and [Blood Browser](https://github.com/context-dot-dev/blood-browser),
an experimental browser that runs without a visible window.

Three tests simulated tasks in an online store. We searched a product
catalog, ran a report on orders and checked stock through an API with a
fixed 200 ms delay. For the fourth test, we loaded a local copy of this site’s
[Scaling guide](/browserthing/docs/scaling/) and switched between light and dark mode.

## Where did we save time?

The percentages show how much less time Blood took than Chromium, from
the first connection until the last session closed.

| Task | One session | Five in parallel |
| --- | ---: | ---: |
| Filter 100 products | 50% | **65%** |
| Process 10,000 orders | 51% | **65%** |
| Load the guide and switch themes | 38% | **61%** |
| Check stock | 14% | **35%** |

Blood saved the most time on the catalog and order report. The stock
check spent most of its time waiting for the API, so switching browsers
saved just 40 ms on one check. With five in parallel, the median fell
from **454 ms to 295 ms**.

The Blood worker also used **66% less CPU time** and **38% less peak
memory**. We measured total CPU time and peak memory for each worker
container, including startup and warmup, and compared the medians of
three runs.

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

[Set up Blood Browser with BrowserThing →](/browserthing/docs/blood-browser-setup/)

<details>
<summary>How we measured the difference</summary>

We compared 30 pairs of runs per task and batch size, alternating which
browser went first. Both browsers were already running. All 240 pairs
passed, and Blood finished sooner in every pair. We calculated the
percentage reduction from each browser’s median time.

Peak memory includes the worker, the browser and any file cache Docker
counts against that container. Shared files can affect the result.

We also repeated the tests with the same container image for both browsers.
Blood finished sooner in all 180 pairs for the product, order and stock
checks. Two Chromium sessions timed out waiting for the search box on
the Scaling guide, so we excluded that page from this second comparison.

The public tests used a separate restricted network. Two visits per
browser per page cannot separate network delays from browser performance.
On follow-up visits to the bookstore, Blood downloaded two formats of
the same icon font. Chromium downloaded one.

</details>
