# Packrat

[![codecov](https://codecov.io/gh/georgebuilds/packrat/graph/badge.svg?branch=main)](https://codecov.io/gh/georgebuilds/packrat)

A TUI-driven archival tool for maintaining local mirrors of Git repositories,
IPFS snapshots, OpenStreetMap regions, Wikipedia pages, RSS/Atom feeds, and
HuggingFace model repositories — all driven by a single TOML manifest.

Use it to keep a personal, offline-recoverable copy of the upstream content
you depend on (source code, datasets, reference pages, news), on local disk
or a NAS, refreshed on a schedule.

## Install

Binary release (latest tag from GitHub Releases):

```bash
curl -sSfL https://raw.githubusercontent.com/georgebuilds/packrat/main/install.sh | bash
```

Homebrew:

```bash
brew install georgebuilds/tap/packrat
```

Download Debian and RPM packages or the Windows ZIP from the
[releases page](https://github.com/georgebuilds/packrat/releases).

From source (Go 1.26+):

```bash
go install github.com/georgebuilds/packrat/cmd/packrat@latest
```

## Quick start

```bash
packrat               # launch the TUI; first run prompts for a storage dir
packrat add <git-url> # add a repo to the manifest from the command line
packrat sync          # run every enabled source non-interactively
packrat sync --quiet  # same, but silent — suitable for cron
```

The manifest lives at `~/.packrat/packrat.toml`. A full example is in
[`testdata/packrat.toml.example`](testdata/packrat.toml.example).

## Data model

Everything archived lives under `settings.storage_base` from the manifest:

| Source       | On-disk layout                                      |
| ------------ | --------------------------------------------------- |
| Git mirror   | `{base}/mirrors/{host}/{org}/{repo}.git` (bare)     |
| HF model     | `{base}/mirrors/huggingface.co/{owner}/{name}.git` (bare, LFS) |
| IPFS snap    | `{base}/snapshots/{cid}/{content,metadata.json}`    |
| OSM region   | `{base}/osm/{slug}/{slug}.osm.pbf` + `region.db`    |
| Wikipedia    | `{base}/wikipedia/{slug}/content/*.html` + `archive.db` |
| RSS/Atom     | `{base}/feeds/{slug}/items/*.html` + `feed.db`      |

Manifest schema (abridged):

```toml
[settings]
storage_base = "/mnt/nas/packrat"

[[repos]]
url      = "https://github.com/charmbracelet/bubbletea"
branches = []          # empty = all refs (currently always all — see below)
lfs      = false       # fetch Git LFS objects
enabled  = true

[[snapshots]]
url = "ipfs://bafy..."
name = "example-dataset"
enabled = true

[[wiki_pages]]
url = "https://en.wikipedia.org/wiki/SQLite"
name = "SQLite"
enabled = true

[[feeds]]
url = "https://go.dev/blog/feed.atom"
name = "Go Blog"
type = "atom"
enabled = true

[[osm_regions]]
name = "Oklahoma"
source = "geofabrik"   # URL resolved from the Geofabrik catalogue
enabled = true
```

Caveats worth knowing:

- `repos.branches` is parsed today but not yet honoured — every clone is a
  full `--mirror`. A warning is printed on clone if the field is set.
- `packrat sync` runs Git, IPFS, Wikipedia, RSS, OpenStreetMap, and
  Hugging Face sync. The TUI’s Sync All runs the same source types.
- In the Maps screen, press `g` to find a downloadable Geofabrik region by
  name and confirm it before saving. Drawn areas can help you explore the map.
  To archive a specific PBF URL, add a custom region with a URL in the manifest.

## Scheduling

The TUI's settings screen toggles a recurring sync. Under the hood it edits
the user's crontab on Linux/macOS (`packrat sync --quiet`) or creates a
`Packrat-Sync` task with `schtasks` on Windows. Supported presets: hourly,
6h, 12h, daily, weekly.

## Plugins (experimental)

Dependency-resolution plugins are shell scripts that emit JSON. Built-in
plugins for `npm`, `cargo`, and `go-mod` ship under `plugins/`. They are
installed to:

- `~/.packrat/plugins/` (user overrides)
- `<prefix>/share/packrat/plugins/` (system / built-in)

Override the built-in lookup with `PACKRAT_DEV_PLUGINS=/path/to/plugins`
while developing. Plugins are invoked by `packrat-deps <repo-url>`, but full
end-to-end resolution against bare mirrors is still a work in progress
(`internal/deps/resolver.go` documents the limitation).

## Project status

Active. GoReleaser publishes tagged releases to GitHub and Homebrew.
The CLI surface and manifest schema are stable
enough for personal use; expect rough edges around dependency resolution
and partial-branch mirroring.

## Contributing / architecture

See [AGENTS.md](AGENTS.md) for the package layout, build/test instructions,
and the open issues a contributor is most likely to hit.

See the [example manifest](testdata/packrat.toml.example).

[Fixture missing file](missing-item-165.md)
