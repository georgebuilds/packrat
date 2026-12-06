# Packrat — Agent / Contributor Notes

This file is for anyone (human or agent) working on the packrat codebase.
It describes the architecture, manifest schema, on-disk layout, and the
sharp edges that are easy to trip over.

For a user-facing intro, see [README.md](README.md).

---

## Project overview

Packrat is a Go CLI/TUI that maintains local archival mirrors of declared
upstream content. The user edits a single TOML manifest at
`~/.packrat/packrat.toml`; `packrat sync` (CLI or scheduled) reconciles
the storage tree against it. The TUI is the primary interactive surface
and is implemented with bubbletea.

**Primary use case:** personal disaster recovery / offline archive for
critical open-source dependencies, datasets, and reference content.

---

## Tech stack

- **Go** — `go 1.26.3` (see `go.mod`); module path
  `github.com/georgebuilds/packrat`.
- **TUI** — `github.com/charmbracelet/bubbletea` + `bubbles` + `lipgloss`.
- **TOML** — `github.com/BurntSushi/toml` for the manifest.
- **Feeds** — `github.com/mmcdole/gofeed` for RSS/Atom parsing.
- **SQLite** — `modernc.org/sqlite` (pure-Go, no CGO) for per-source
  metadata stores (OSM regions, Wikipedia snapshots, RSS items).
- **HTTP** — standard library `net/http`. IPFS fetching uses the public
  gateway (`https://ipfs.io`) with a local-daemon (`127.0.0.1:8080`)
  probe and fallback. No `curl` dependency.
- **Git** — shells out to the system `git` binary; LFS support requires
  `git-lfs` on `PATH`.
- **Release** — GoReleaser builds `cmd/packrat` for linux/darwin/windows
  on amd64/arm64. Artifacts: tarballs, deb/rpm via `nfpms`, Homebrew tap,
  Chocolatey.

CGO is disabled (`CGO_ENABLED=0`); everything cross-compiles cleanly.

---

## CLI binaries

Only `cmd/packrat` is released. The others are developer / debugging
single-source runners that share the same internal packages.

| Binary             | Purpose                                                    | Released? |
| ------------------ | ---------------------------------------------------------- | --------- |
| `cmd/packrat`      | User-facing TUI + `add` / `sync` / `version` subcommands.  | Yes       |
| `cmd/packrat-deps` | Dependency-plugin runner for a single repo from manifest.  | No        |
| `cmd/packrat-sync` | Git-only sync of all manifest repos with verbose output.   | No        |
| `cmd/packrat-ipfs` | IPFS-only sync of all manifest snapshots.                  | No        |
| `cmd/packrat-osm`  | OSM-only sync of all manifest regions.                     | No        |
| `cmd/packrat-rss`  | RSS/Atom-only sync of all manifest feeds.                  | No        |
| `cmd/packrat-wiki` | Wikipedia-only archival of all manifest pages.             | No        |

`packrat sync` runs Git + IPFS + Wikipedia + RSS. **OSM is not included
in the unified sync today** — it can only be triggered from the OSM map
screen in the TUI or via `packrat-osm`. This is a latent gap rather than
a deliberate decision (see Open issues).

---

## Package architecture (`internal/`)

| Package      | Responsibility                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------ |
| `cli`        | Tiny shared helpers (`FormatBytes`, manifest-path lookup, banner). Used only by `cmd/*` binaries. |
| `config`     | Manifest schema + atomic load/write with a sibling `O_CREATE|O_EXCL` lockfile. `AddRepo` helper. |
| `deps`       | Dependency-resolution orchestrator. Wraps `plugins.DetectPlugins`/`Execute`. Bare-mirror limitation. |
| `git`        | Bare-mirror `clone --mirror` / `fetch --prune --all`, optional LFS, per-repo `SyncResult` aggregation. IO redirectable via `SyncOpts` so TUI doesn't corrupt the alt-screen. |
| `ipfs`       | Snapshot fetch via local-daemon-then-public-gateway, atomic temp-file + rename, sidecar `metadata.json`. CIDv0-safe URL parsing. |
| `osm`        | Geofabrik index lookup, PBF download, per-region SQLite (`region.db`), tile renderer + ASCII map renderer for TUI region selector. |
| `wiki`       | Page-content fetch (delegates to `internal/web`), Wikipedia search API for the TUI picker.       |
| `web`        | Generic URL snapshot: SHA-256 content hashing, change detection, SQLite (`archive.db`) of past snapshots. Used by `wiki`. |
| `rss`        | Feed parsing via `gofeed`, dedup by item GUID, content body persisted as HTML, SQLite (`feed.db`). |
| `plugins`    | Plugin discovery (`~/.packrat/plugins` ⇒ `<prefix>/share/packrat/plugins`), JSON-over-stdout exec contract. `PACKRAT_DEV_PLUGINS` overrides built-in lookup. Plugin names are validated against `storage.SafeSegment`. |
| `scheduler`  | crontab edits on Unix, `schtasks` on Windows. Manages a single packrat-owned schedule line/task. |
| `storage`    | `Slugify`, `SafeSegment`, `MirrorPath`, `SnapshotPath`. The single source of truth for path conventions. Defense-in-depth for path-traversal. |
| `ui`         | All bubbletea models: welcome wizard, main menu, repo list, add-repo form, wiki/rss lists, sync screen, OSM ASCII map, settings (schedule toggle). |

---

## Manifest schema

Defined in `internal/config/manifest.go`. A working example with every
section populated is in `testdata/packrat.toml.example`. Top-level
sections: `settings`, `[[repos]]`, `[[snapshots]]`, `[[wiki_pages]]`,
`[[feeds]]`, `[[osm_regions]]`, `[[hf_models]]` (HuggingFace model repos
mirrored as `{base}/mirrors/huggingface.co/{owner}/{name}.git` via the same
`internal/git` pipeline with `LFS=true`).

Key fields and current behaviour:

- `repos.branches []string` — parsed but **not honoured** by `git.Clone`.
  Mirrors are always full `--mirror`. `git.CloneWithOpts` prints a warning
  when this field is set. See the `TODO(phase2)` in `internal/git/mirror.go`.
- `repos.lfs bool` — runs `git lfs install --skip-repo` + `git lfs fetch
  --all`. `Fetch` auto-detects an existing `lfs/` directory even if the
  manifest flag is unset.
- `repos.resolve_deps` / `repos.dependency_plugins` — wire dependency
  resolution; see "Plugins" below.
- `feeds.type` is informational; gofeed sniffs the actual format.
- `osm_regions` with `source = "geofabrik"` and no `url` triggers a
  catalogue lookup (`FindRegion`). bbox fields are optional and currently
  left at zero for geofabrik entries; only custom regions populate them.

---

## Storage layout

All paths are relative to `settings.storage_base` (e.g.
`/mnt/nas/packrat`). Owned and shaped by `internal/storage/paths.go`:

```
{base}/
├── mirrors/{host}/{org}/{repo}.git         # bare git mirrors
├── snapshots/{cid}/
│   ├── content                             # raw IPFS payload
│   └── metadata.json                       # url, cid, fetched_at, size, gateway_used
├── osm/{slug(name)}/
│   ├── {slug}.osm.pbf                      # PBF extract
│   └── region.db                           # SQLite: regions table
├── wikipedia/{slug(name)}/
│   ├── content/{unixnano}-{rand}.html      # per-fetch HTML snapshots
│   └── archive.db                          # SQLite: snapshots table (url, hash, size, ...)
└── feeds/{slug(name)}/
    ├── items/{unixnano}-{slug(title)}.html # per-item content bodies
    └── feed.db                             # SQLite: items table (guid PK, hash, ...)
```

The slug function is at most 80 bytes, ASCII `[a-z0-9-]`, trimmed of
boundary dashes, never empty. `SafeSegment` is used as a paranoid check
before any path is written, blocking `.`, `..`, leading-`.`, slashes,
and NUL bytes.

---

## Plugins

The dependency-resolution system is built around small shell scripts that
write a JSON envelope to stdout. Built-in plugins (`plugins/{npm,cargo,go-mod}.sh`)
ship in the release tarball under `plugins/*.sh` and are installed to
`<prefix>/share/packrat/plugins/` by the homebrew/deb/rpm specs and to
`~/.packrat/plugins/` by `install.sh`.

Lookup order in `internal/plugins/executor.go`:

1. `$PACKRAT_DEV_PLUGINS` if set (developer override).
2. `~/.packrat/plugins/{name}.sh` (user override).
3. `<exe-dir>/../share/packrat/plugins/{name}.sh` (system install).

There is intentionally **no** `<exe-dir>/plugins/` fallback: if packrat
lives in `/usr/local/bin`, that sibling path would be world-relevant.

Plugin contract:

- Inputs (env): `PACKRAT_REPO_PATH`, `PACKRAT_MANIFEST_FILE`,
  `PACKRAT_STORAGE_BASE`.
- Output (stdout JSON): `{"dependencies": [{source, name, version, url?}]}`.
- Exit codes: `0` success, `1` error (stderr surfaces to caller), `2`
  skip (treated as empty result).

`packrat-deps <repo-url>` runs detection + execution end-to-end for one
manifest repo. Bare mirrors have no working tree, so detection currently
finds nothing — see `ErrBareMirrorNoWorktree` in `internal/deps/resolver.go`.

---

## Scheduling

`internal/scheduler/cron.go` writes a single `packrat sync --quiet` line
to the user's crontab (Unix) or creates a task named `Packrat-Sync` with
`schtasks` (Windows). Presets: `hourly`, `6h`, `12h`, `daily`, `weekly`.
A custom-cron entry is detected and surfaced as `Interval: "custom"`,
but the UI only writes presets. Existing crontab lines that look like
packrat-sync entries are stripped on update so a misconfigured upgrade
can't leave two scheduled copies.

---

## Test strategy

Coverage today is light. Honest summary:

| Area                  | Status                                                       |
| --------------------- | ------------------------------------------------------------ |
| `internal/storage`    | Decent unit coverage (`paths_test.go`) — slugify, traversal. |
| `internal/git`        | One smoke test (skipped without `PACKRAT_INTEGRATION=1`) plus two pure-Go tests for skip/error paths. |
| Everything else       | No tests.                                                    |

If you're adding logic to `ipfs`, `web`, `rss`, `osm`, `scheduler`, or
`plugins`, add unit tests in the same package — there's no shared test
harness to learn first.

Run tests:

```bash
go test ./...                                       # fast, no network
PACKRAT_INTEGRATION=1 go test ./internal/git/ -v    # live git clone
```

---

## Build / release

```bash
go build -o /tmp/packrat ./cmd/packrat
goreleaser release --snapshot --clean   # local artifact build
```

The release pipeline is GitHub Actions; `.goreleaser.yaml` is the source
of truth. `scripts/setup-homebrew-tap-secret.sh` is for one-time PAT
configuration of the homebrew tap.

## Worktree lifecycle

For git worktrees, use the idempotent `Makefile` targets backed by
`scripts/tree-bootstrap.sh` and `scripts/tree-teardown.sh`:

```bash
make tree-bootstrap   # ensure shared GOMODCACHE/GOCACHE and run `go mod download`
make tree-teardown    # remove worktree-local binaries, coverage files, and dist/
```

`tree-bootstrap` reuses the shared `GOMODCACHE` and `GOCACHE` directories
across sibling worktrees (and exits cleanly with a warning if `go` is not
installed on the host). `tree-teardown` removes worktree-local artifacts
(`packrat`, `packrat-*`, `coverage.txt`, `coverage.html`, `*.out`, `dist/`)
without touching shared Go caches.

---

## Open issues / known sharp edges

These are the things a future contributor (or audit pass) is most likely
to hit. They're either explicit `TODO`s in the code or unresolved gaps
spotted while writing this doc.

- **`packrat sync` does not run OSM.** Both `cmd/packrat/main.go` and
  `internal/ui/sync.go` orchestrate git/ipfs/wiki/rss but skip
  `osm.Sync`. The OSM regions in the manifest only get fetched from the
  TUI's OSM map screen or via the dev-only `packrat-osm` binary.
- **`repos.branches` is parsed but ignored.** `git.CloneWithOpts` warns
  and falls through to full `--mirror`. Implementing this needs
  `--single-branch` + per-branch fetch refspecs and a way to migrate
  already-mirrored bare repos.
- **Dependency resolution does not work on bare mirrors.** `deps.Resolve`
  surfaces `ErrBareMirrorNoWorktree` when asked, because plugin
  detection inspects on-disk manifest files. Either checkout a temp
  worktree or pivot to `git ls-tree` + `git show HEAD:<path>`.
- **IPFS directory CIDs are not supported.** `ipfs.Download` writes a
  single flat `content` file. A directory CID will land as a useless
  blob. `TODO(phase2)` in `internal/ipfs/fetch.go`.
- **OSM region bbox is never populated for Geofabrik regions.** Geometry
  is captured as raw JSON in `geofabrikFeature.Geometry` but not parsed;
  `regionFromFeature` leaves all bbox fields at zero. This means the
  `regions` table stores zero-bbox rows for any Geofabrik-sourced entry.
- **`packrat add` requires an existing manifest** (the TUI wizard
  creates it on first run). Running `packrat add` before ever launching
  the TUI returns `manifest not found … run packrat to complete setup
  first`.
- **No structured logging.** Everything is `fmt.Fprintf` to stdout/
  stderr or captured into per-result `Output` strings. Fine for a CLI;
  if anything starts running long-lived, revisit.

---

## Non-goals

- Full Git forge mirroring (Gitea/Forgejo own that space).
- Package-manager-style dependency graph resolution / version pinning.
- Multi-user or server mode.
- A non-TUI GUI (terminal only; ASCII map is the closest it gets).

---

## Pointers for new contributors

Read this file, then `internal/config/manifest.go` and
`internal/storage/paths.go` — together they define everything the rest
of the codebase manipulates. After that, the per-source packages
(`git`, `ipfs`, `osm`, `wiki`, `rss`) all follow the same shape: a
`Sync(manifestPath) ([]Result, error)` entrypoint, structured errors,
and atomic-write + sqlite (where applicable) for durability.
