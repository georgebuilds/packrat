# Packrat

A TUI-first tool for maintaining local archival mirrors of Git repositories and IPFS snapshots.

## Features (Planned)

- Git repository mirroring (bare repos, incremental sync)
- IPFS snapshot archival (gateway-based, no daemon required)
- OpenStreetMap region downloads
- Wikipedia page monitoring
- Interactive terminal UI (bubbletea)

## Status

Under active development - not ready for use yet

## Roadmap

- [ ] Phase 1: Git + IPFS + Basic TUI
- [ ] Phase 2: OpenStreetMap support with ASCII map selector
- [ ] Phase 3: Wikipedia page archival

## Development

See `AGENTS.md` for architecture and agent coordination.

```bash
# Build and run
go build ./cmd/packrat
./packrat
```
