# Packrat Development Agents

## Project Overview

**Packrat** is a Go-based TUI tool for maintaining local archival mirrors of public Git repositories, with planned support for OpenStreetMap region data and Wikipedia pages. Core philosophy: declarative manifest-driven sync with interactive terminal UI.

**Primary use case:** Personal disaster recovery / archival for critical open-source dependencies.

**Tech stack:**
- Go 1.21+
- bubbletea for TUI framework (from start - TUI-first design)
- Git bare repositories for storage
- TOML for manifest format
- IPFS gateway fetching (curl-based, no daemon required)

---

## Agent Roles

### 🏗️ Scaffolder
**Trigger:** Initial project setup, new major features  
**Responsibilities:**
- Create Go module structure
- Set up CI/CD scaffolding
- Define directory layout and conventions
- Initialize manifest schema (TOML)

**Key decisions:**
- Storage path convention: 
  - Git mirrors: `{storage_base}/mirrors/{host}/{org}/{repo}.git`
  - IPFS snapshots: `{storage_base}/snapshots/{cid}/`
  - User configurable via manifest or first-run prompt (NAS-friendly)
- Manifest location: `~/.packrat/packrat.toml` (separate from data storage)
- Bare repos only (no working trees)
- IPFS downloads via gateway (https://ipfs.io) with local daemon fallback

### 🔧 Core Developer
**Trigger:** Feature implementation, business logic  
**Responsibilities:**
- Git clone/fetch/prune operations
- IPFS snapshot fetching (gateway + optional local daemon)
- Manifest parsing and validation
- Sync orchestration (multi-repo, multi-snapshot, incremental)
- OSM region resolution (Nominatim API, bbox handling)
- Wikipedia page monitoring

**Code standards:**
- Clean architecture: separate `internal/git`, `internal/ipfs`, `internal/osm`, `internal/wiki` packages
- Error wrapping with context
- Structured logging (zerolog or similar)

### 🎨 TUI Developer
**Trigger:** All UI work - starting from initial scaffold  
**Responsibilities:**
- bubbletea models and views (from day 1)
- First-run setup wizard (storage path selection, manifest initialization)
- Repo/snapshot list navigation
- Status display (last sync, disk usage, errors)
- Interactive ASCII map selector for OSM regions
- Progress indicators for sync operations
- Inline help/keybinding display

**Design constraints:**
- Works in 80x24 terminal minimum
- Keyboard-first navigation (vim-style hints preferred)
- No mouse required
- TUI-first design: all commands available via interactive mode
- First-run experience: prompt for storage base directory, offer common defaults (/mnt/nas, ~/packrat-data, etc)

### 📝 Documentation Writer
**Trigger:** After feature completion, before releases  
**Responsibilities:**
- README.md with quickstart
- CLI help text
- Manifest schema reference
- Architecture decision records (ADRs) for major choices

---

## Communication Protocols

### Context Handoff Format
When passing work between agents, use this structure:

```markdown
**Task:** [One-line description]
**Completed:** [What was done]
**Next Agent:** [Who should pick this up]
**Context:**
- [Key decision 1]
- [Key decision 2]
**Open Questions:**
- [Anything blocking or needs input]
```

### File Locations
- `/cmd/packrat/main.go` - CLI entrypoint (launches bubbletea app)
- `/internal/` - Private application code (not importable)
  - `/internal/git/` - Git mirroring operations
  - `/internal/ipfs/` - IPFS snapshot fetching
  - `/internal/ui/` - bubbletea TUI components
  - `/internal/config/` - Manifest parsing
  - `/internal/storage/` - Path conventions
- `/pkg/` - Public libraries (if any, prefer internal)
- `/testdata/` - Test fixtures (manifests, mock repos)
- `/.packrat/` - Local dev runtime directory (gitignored)

---

## Feature Roadmap

### Phase 1: MVP (Git + IPFS + Basic TUI)
- [x] Project scaffold
- [ ] First-run setup wizard (storage path selection)
- [ ] Manifest parser (Git repos + IPFS snapshots)
- [ ] Single repo clone to bare mirror
- [ ] IPFS snapshot fetch (gateway with local daemon fallback)
- [ ] Multi-repo/snapshot sync command
- [ ] Basic bubbletea TUI (list view, status, sync trigger)
- [ ] Status reporting (in TUI and via CLI flag)

### Phase 2: OSM Support
- [ ] Nominatim region resolution
- [ ] Bbox coord input
- [ ] Interactive ASCII map selector
- [ ] Geofabrik extract download
- [ ] Regional update tracking

### Phase 3: Wikipedia
- [ ] Page list in manifest
- [ ] HTML snapshot fetch
- [ ] Diff detection (hash-based)
- [ ] Archive rotation

---

## Constraints and Non-Goals

**Constraints:**
- TUI-first: interactive mode is primary interface, CLI flags secondary
- No GUI (terminal UI only, exception: ASCII map rendering)
- No database (manifest file is source of truth)
- No network calls during normal operation (sync is explicit)
- No auto-discovery (user declares what to archive)
- IPFS: gateway-first (no daemon required), local daemon as optimization

**Non-Goals:**
- Full Git forge mirroring (not competing with Gitea/Forgejo)
- Dependency graph resolution (not a package manager)
- Version pinning or SemVer tracking
- Multi-user or server mode

---

## Current State

**Active Branch:** main  
**Last Updated:** 2026-05-15  
**Next Milestone:** Phase 1 complete

**Open Decisions:**
- ASCII map library choice (termui vs bubbletea-only)
- IPFS local daemon detection strategy (process check vs API ping)
- OSM data format preference (PBF vs XML)
- Wikipedia snapshot format (raw HTML vs Markdown conversion)

---

## Testing Strategy

**Unit tests:** Standard `go test` with table-driven tests  
**Integration tests:** Test against real Git repos in `testdata/`  
**TUI tests:** bubbletea's test helpers for model updates  
**Manual tests:** `./packrat` against actual GitHub repos before release

**Coverage target:** 70%+ for core logic, TUI can be lower
