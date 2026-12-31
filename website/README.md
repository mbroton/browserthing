# BrowserThing website

The landing page uses Astro. Documentation uses Starlight and Markdown. The site
is built as static files for `https://mbroton.github.io/browserthing/`.

## Develop

Use Node.js 22.12 or later and npm 9.6.5 or later.

```sh
cd website
npm ci
npm run dev
```

Open `http://localhost:4321/browserthing/`. Docs start at
`http://localhost:4321/browserthing/docs/`.

## Verify the production build

```sh
npm run check
npm run build
npm run preview
```

Starlight builds the Pagefind search index during the production build. Test
search with `npm run preview`; the development server does not provide the
production search index.

The build also validates internal documentation links, heading anchors, and
Markdown export targets. Broken links fail the build, including in pull
requests. External sites are not fetched during the build.

## Edit content

```text
src/pages/index.astro          Landing page
src/components/Pool.astro      Landing page timeline of one worker
src/components/Film.astro      Landing page film, hosted on GitHub
src/components/Race.astro      Landing page browser reuse comparison
src/components/Command.astro   Landing page code blocks with a copy button
src/components/Icon.astro      Landing page icons, copied from the Starlight icon set
src/styles/landing.css         Landing page styles
src/styles/docs.css            Starlight theme colors and fonts
src/content/docs/docs/         Documentation at /docs/
public/downloads/              Release-pinned quick-start files
```

Use `import.meta.env.BASE_URL` for links and assets in Astro files. Markdown
docs use paths starting with `/browserthing/`, such as
`[configuration](/browserthing/docs/configuration/#worker)`. These paths work in
both HTML and exported Markdown. Add docs pages to the sidebar in `astro.config.mjs`.

The product message is **Stop launching a browser for every Playwright task.**
Lead with why the pool exists: applications with many short browser tasks pay
repeated startup costs, while browsers kept alive indefinitely can use more
memory or become unstable. BrowserThing reuses running browsers, cleans up
sessions, and replaces browsers after a configurable number of sessions.

Keep the README, landing page, site metadata, and docs overview aligned with this
purpose. Developers keep normal Playwright code in their applications and connect
through one WebSocket endpoint. Separate workers let browser capacity grow
independently of application capacity. Keep specific tasks, such as screenshots,
as examples in the guides.

State the trade-off with the benefit: the pool serves your own applications and
trusted clients. Browser contexts separate cookies and storage, but sessions
share a browser process on each worker. The team still deploys and updates the
service. Keep performance claims limited to the measured workload; the short-task
benchmark does not establish a general speed advantage over Browserless.

## Markdown access

`starlight-page-actions` provides page copy controls and static `.md` files.
For example, `/browserthing/docs/api/` has a Markdown version at
`/browserthing/docs/api.md`. The docs home is `/browserthing/docs.md`.

`starlight-llms-txt` generates `/browserthing/llms.txt`, `llms-full.txt`, and
`llms-small.txt` from the same content. Leave Page Actions' `baseUrl` unset so
it does not generate a second `llms.txt`. No AI account or chat backend is used.

Page copy needs HTTPS or localhost because it uses the browser Clipboard API.

## Release updates

`release.json` holds the documented BrowserThing release and its Playwright
client versions. Docs pages and `public/downloads/docker-compose.yaml` use them
through placeholders such as `{{release}}`, `{{playwright}}`,
`{{playwright-minor}}`, and `{{playwright-python}}`. The build fills them and
fails if a placeholder is left. When the documented release changes, update
`release.json`. Check that each client version exists on npm and PyPI; the
Python package does not publish every patch release. If the release changed the
root Compose file, copy the change to `public/downloads/docker-compose.yaml`.

Release-specific changes and upgrade steps go in the GitHub release notes, not
in the upgrade guide.

The README, server README, worker README, and OpenAPI document in the repository
are the sources for the first set of guides. Check behavior against the release
code when changing those guides.

### Experimental Blood worker

The [Blood download](public/downloads/docker-compose.blood.yaml) pins all
BrowserThing images separately from `release.json`. To publish a new Blood
worker, bump its tag in that file and the [setup guide](src/content/docs/docs/blood-browser-setup.md).
The [workflow](../.github/workflows/worker-blood.yml) tests the demo on pull
requests. On `main` it publishes the tested image when the download changes.
It keeps existing tags and never updates `latest`. For the first release,
make the package public in GitHub and rerun the public pull check.

## Publish

`.github/workflows/website.yml` checks and builds pull requests. It deploys
changes to `main` when website files or the workflow change. It also supports a
manual run on `main`. Pull requests and manual runs on other branches cannot
deploy the production site.

In repository **Settings → Pages**, select **GitHub Actions** as the source.
The workflow uses GitHub's token; no domain or extra deployment secret is needed.

The Go server and Playwright workers run separately from this documentation site.
