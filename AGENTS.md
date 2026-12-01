# AGENTS.md

lightyear is an image processing platform. Users upload images and describe the output once as `ImageOptions`. A Go API and orchestrator schedule jobs, and a Rust worker processes them with libvips. A browser sandbox runs the same libvips through wasm-vips. The design docs are in `docs/` (Chinese); start at `docs/architecture/overview.md`.

## Guardrails

- `.env` points at **shared cloud services** (Neon Postgres, Upstash Redis, R2). Run tests, migrations and binaries only against local services, with the variables set explicitly on the command line.
- Go database tests read `TEST_DATABASE_URL`. Point it at a disposable local Postgres; without it, those tests are skipped.
- `go run ./server/cmd/migrate -reset` drops every table. The user runs it, never an agent.
- Keep `rust-toolchain.toml` on nightly.

## Coupled changes

A change on the left is incomplete until the right is done in the same commit.

| Change | Also do |
| :--- | :--- |
| `compute/crates/types/src/image_options.rs` | `task gen:types`; update `docs/contracts/fixtures/image-options.json` and the Go mirror `server/internal/imageoptions`; update `docs/contracts/image-options.md` |
| Defaults or canonicalization of `ImageOptions` | Bump both artifact key prefixes, `image-options/vN` (`server/internal/imageoptions`) and `compression-target/vN` (`server/internal/compression`), or old outputs get reused |
| The target search in `compute/crates/optimize`, or what a `target` means | Bump the `compression-target/vN` prefix in `server/internal/compression`, or old search results get reused |
| `protocol.rs` or `server/internal/task/queue.go` | Change the other side and `docs/contracts/fixtures/{dispatch,dispatch-target,dispatch-url,results}-v2.json` |
| `compute/crates/imageops` | Mirror it in `web/app/lib/vips-ops.ts` (or the reverse), then run `task test:consistency` |
| Models in `server/internal/models` | Check `server/internal/schema` (drops and enums) and the data model in `docs/architecture/overview.md` |
| i18n text | All six files in `web/i18n/locales` |
| A decision, or a change to one | A row in `docs/decisions.md` with the reason and the rejected options; mark the row it replaces |

## What goes in git

Commit only documents that stay true as the code evolves: architecture, design rules, contracts, guides, and the decisions in `docs/decisions.md` with their reasons and trade-offs. Plans, known issues, audits, verification notes, status and anything else that goes stale once the work is done belong in Linear, not in git. Scratch files and one-off scripts stay out of the repo entirely: keep them in your scratchpad or in `temp/` (ignored).

## Work tracking

Linear: project **lightyear**, team **STA** (issues `STA-NN`). The repo is public, so describe unfixed security problems only in Linear, never in commits, PRs, GitHub issues or docs.

- **Pick**: milestones are batches worked in order (批次 1 before 批次 2). An issue is ready when earlier milestones are done and every blocked-by issue is done. An issue labelled `Decision` waits for the user's choice: ask them.
- **Start**: read the issue (问题 / 改法 / 验收 / 同时改), confirm in the code that the problem still exists, set it to In Progress, and work on its Linear branch name (it contains `sta-NN`). When 改法 no longer fits the code, solve the 问题 and record what you did instead.
- **Finish**: every 验收 item is ticked. Comment on the issue with what changed, how it was verified, and what is left. Leftover work becomes a new issue in the project, with a milestone and blocked-by where needed. Set the issue to Done when the change lands.

## Done means

- `task check` passes. It covers Go build, cargo check, vue-tsc, and whether the schema and TS types are up to date.
- Tests for each area you touched pass:
  - Go: `go test -race ./server/...` (or `task test:server`) with `TEST_DATABASE_URL` set. Keep `-race` on: a data race can crash the API process.
  - Rust: `cargo test --workspace`. It needs `cjxl` and `djxl`.
  - Image behavior: also run `task test:fixtures` and `task test:consistency`.
- UI changes have been viewed in a browser (`task web`, port 3000).
- The Linear issue is finished as described in Work tracking.
- `task doctor` lists the toolchain (libvips ≥ 8.17, libavif ≥ 1.1, cjxl/djxl, Node ≥ 23.6).

## Gotchas

- Starting a binary inside the repo picks up the shared `.env` for every variable you did not set. The Go config reads `./.env` and `../.env`, and the Rust worker's `dotenvy` searches every parent directory. Start processes from a directory outside the repo, or set every variable the process reads.
- On macOS with Homebrew, libarchive is keg-only, so pkg-config cannot resolve libvips and `task check:compute` and `task doctor` fail. Prefix the command with `PKG_CONFIG_PATH="$(brew --prefix libarchive)/lib/pkgconfig"`.
- libvips silently ignores an unknown option name. To prove an encoder or loader option has an effect, read the output back in a test and check it.
- `thumbnail` always outputs 8-bit. Sources deeper than 8-bit take the `full_depth` path in `compute-imageops`.
- wasm-vips runs under Node (`node scripts/consistency.ts`), not Bun, which hangs on its threads. It cannot do HEIC, and it cannot read JXL files that carry Exif.
- `scripts/fixtures/quality/` is generated by `scripts/fixtures/generate_quality_fixtures.sh`. Regenerate with the script instead of editing the files.
