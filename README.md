# padc

`padc` is a Go CLI and TUI for collaborative **Classic Robin** development in **Power Automate Desktop** (PAD).
It bridges an AI agent (headless `--json` commands for Action KB lookup, validation, and context packs) with a human operator (fast clipboard packaging with `ControlRepository`, round-trip learning, and Vim-first TUI).

> **Scope:** Classic Robin (`$'''...'''`) only. Power Fx is intentionally out of scope.

## Status

**Phases 0–3 complete:**
- Headless CLI (`--json`, strict `0`/`1`/`2` exit codes): `list`, `export`, `status`, `watch`, `clip` (with `--bootstrap`), `learn`, `connections`, `alias`, `check`, `kb` (`search`/`show`/`modules`/`update`), `context`, `version`.
- Embedded Classic Robin Action KB (`v3.5.1`, 1,135 actions, 46 modules, 44 types) + updateable cache in `%USERPROFILE%\.padc\kb\`.
- 3-layer validator (`SYNTAX` + `KB` + `REFS` + `STATIC`), certified against the 456-probe corpus (`106/106` silent rejections).
- Tuxedo-style interactive TUI (Bubble Tea v2 + Lip Gloss v2): 5 themes, 3 densities with `config.toml` hot-reload, Vim motions/chords/visual mode, Command Palette, Help, Theme Picker, 4 split-pane views, and ~250 ms live external-edit watcher.
- Official AI agent skill: [skills/padc/SKILL.md](skills/padc/SKILL.md).
- Windows MSI packaging (WiX v5 + `go-winres`) and GitHub Actions CI/CD release pipelines.

See [PADC_PLAN.md](PADC_PLAN.md) for the full architecture and roadmap.

## Development

Prerequisites:
- Go 1.27+
- [Task](https://taskfile.dev) (optional, recommended)
- For Windows MSI packaging: .NET SDK 8+ and [`go-winres`](https://github.com/tc-hib/go-winres) (`task tools:install`)

Common commands:

```powershell
# Format check, go fix diff, go vet, and race tests
task check

# Build binary into bin/padc.exe with Git version/commit/date injected
task build

# Build Windows PE metadata + WiX v5 MSI installer into build/
task msi
```

Without `task`:

```powershell
go fix ./...; go vet ./...; go test ./...
go build -o bin/padc.exe ./cmd/padc
```

## CLI Exit Code Contract

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Domain or validation error |
| `2` | Usage error (invalid flags, arguments, or missing subcommand with `--json`) |

When `--json` is passed, `stdout` contains pure JSON with no ANSI escape codes and errors are written as structured JSON to `stderr`.

## Releases

Versioning follows a **Single Source of Truth** driven by annotated Git tags (`vX.Y.Z`):

```powershell
task release:tag TAG=v0.1.0
git push origin v0.1.0
```

Pushing a `vX.Y.Z` tag triggers `.github/workflows/release.yml`, which:
1. Gates the release on `gofmt`, `go fix -diff ./...`, `go vet ./...`, and `go test -race ./...`.
2. Builds `x64` (`amd64`) and `arm64` executables and WiX v5 `.msi` installers with embedded Windows PE version metadata.
3. Generates `checksums.txt` (SHA-256) and publishes a GitHub Release with auto-generated notes.

## Attribution

The embedded Classic Robin Action Knowledge Base (`assets/kb/`) and regression probe corpus (`testdata/probe-corpus.json`) are derived from [JoeG592/pad-robin-action-kb](https://github.com/JoeG592/pad-robin-action-kb) by **Joe Green**, licensed under **CC BY 4.0**. See [assets/kb/LICENSE-CC-BY-4.0.txt](assets/kb/LICENSE-CC-BY-4.0.txt).
