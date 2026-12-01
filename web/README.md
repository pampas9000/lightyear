# Web

Nuxt 4 frontend for `lightyear`: the product UI, the thin API client and proxy, and the in-browser sandbox running libvips through wasm-vips.

Contracts and behavior live in the docs site: [Getting started](../docs/getting-started.md), [HTTP API](../docs/contracts/http-api.md), [ImageOptions](../docs/contracts/image-options.md), [Known limitations](../docs/compute/limitations.md).

## Stack

- Nuxt 4 (`srcDir: app`) + Vue 3.5 + Vite
- Tailwind CSS 4 (CSS-first, no `tailwind.config`)
- shadcn-nuxt + reka-ui primitives
- @nuxtjs/i18n with 6 locales (`en-US` default, `zh-Hans`, `zh-Hant`, `ja-JP`, `de-DE`, `fr-FR`)
- TanStack Query (vue-query) for server state, Uppy (S3 multipart uploads), wasm-vips, VueUse

## Responsibilities

- user interface, upload flow, task submission and status views
- API client with session-cookie auth and error-code mapping
- transparent proxying of `/api/**` to the Go backend
- local image processing with wasm-vips in a Web Worker

Out of scope: scheduling, persistence, auth decisions.

## Directory layout

```text
web/
├── app/
│   ├── app.vue                 # shell (auth modal, toaster, user fetch)
│   ├── layouts/default.vue
│   ├── pages/                  # index (sandbox), overview, tasks/*, settings/{api-keys,usage}
│   ├── components/             # ImageOptionsForm, TaskRetryDrawer, JobErrorDialog, AuthModal;
│   │                           # new-task/*, sandbox/*, task/*, ui/*
│   ├── composables/            # useApi, useAuth, useVips, upload and sandbox queues, drafts, presets
│   ├── composables/queries/    # TanStack Query hooks per resource
│   ├── plugins/                # vue-query, Temporal and the shared clock
│   ├── lib/                    # image-options helpers, vips-ops (browser twin of compute-imageops)
│   ├── lib/types/              # API DTOs; image-options.ts is generated (task gen:types)
│   ├── workers/                # vips.worker.ts (sandbox), sha256.worker.ts (upload hashing)
│   └── assets/styles/main.css  # Tailwind 4 @theme tokens
├── server/routes/api/          # /api/** proxy to the Go API (NUXT_API_BASE)
├── i18n/locales/               # 6 locale files
└── nuxt.config.ts
```

## Integration surface

- **API**: `useApi` creates a `$fetch` client with `baseURL: /api`; the server route `server/routes/api/[...path].ts` proxies `/api/**` to `runtimeConfig.apiBase` (`NUXT_API_BASE`, default `http://localhost:8080`), forwarding `Origin` unchanged and passing redirects and their `Set-Cookie` through (`redirect: "manual"`). The session is the HttpOnly `session_id` cookie the API sets: the browser sends it on these same-origin requests, server rendering forwards the incoming `cookie` header, and page scripts never read it. A 401 on the client signs out (`POST /api/logout`) and opens the auth modal.
- **Sandbox**: `useVips` starts `vips.worker.ts` on first use; the worker loads wasm-vips with the AVIF/HEIF and JXL modules (Vite `?url` imports), blocks untrusted loaders like the server, and runs `lib/vips-ops.ts`. Results come back as transferable `Uint8Array`s. wasm-vips needs `SharedArrayBuffer`, so `nuxt.config.ts` sends COOP `same-origin` + COEP `credentialless` on every route (client-side navigation into the sandbox must already be isolated).
- **Options UI**: `ImageOptionsForm.vue` edits an `ImageOptions` and hides fields that do not apply; the new-task page, workflow presets, the retry drawer and the sandbox (without HEIC) all use it. `scripts/consistency.ts` checks that `vips-ops.ts` produces the same artifacts as `compute-imageops`.

## Development

From the repo root:

```bash
task bootstrap       # bun install
task web             # or: bun run dev:web   (:3000)
task check:web       # vue-tsc, and no Date outside Temporal
task build:web       # Nuxt bundle
task gen:types       # after changing ImageOptions in compute-types
```

## Features

- Sign-in with password, Google or GitHub; API keys and usage under Settings
- Task creation, listing, status polling every 2 s while a task is active, retry and cancel
- Multipart uploads that skip files already stored (by SHA-256), drafts and workflow presets
- Sandbox on wasm-vips: queue, per-file options, comparison views, batch download
- i18n across six locales

## Limitations

- No frontend tests: `task test:web` type-checks only
- The sandbox is unavailable in Safari (no COEP `credentialless`) and cannot read or write HEIC (see [Known limitations](../docs/compute/limitations.md))
