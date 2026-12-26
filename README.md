# padc

`padc` is a desktop app, CLI, and TUI for collaborative **Classic Robin** development in **Power Automate Desktop** (PAD). It bridges an AI agent (headless `--json` commands for Action Knowledge Base lookup, validation, and context packs) with a human operator (clipboard packaging with `ControlRepository`, round-trip learning, and a Vim-first TUI).

> **Scope:** Classic Robin (`$'''...'''`) only. Power Fx is intentionally out of scope.

## Installation

### Desktop app (recommended for most people)

Download `padc-desktop-<version>-windows-amd64-installer.exe` from [GitHub Releases](https://github.com/Khaym03/padc/releases) and run it. It needs no administrator rights, also installs the `padc` command that AI agents use, and keeps both up to date.

If you installed `padc` with the MSI before, uninstall it: that copy takes priority in `PATH` and does not update itself.

### Install only the `padc` command

**Windows MSI installer (recommended):**

Download the latest `x64` or `arm64` `.msi` installer from [GitHub Releases](https://github.com/Khaym03/padc/releases) and run it.

**Using Go:**

```powershell
go install github.com/Khaym03/padc/cmd/padc@latest
```

### Install the AI Agent Skill

Install the official skill from [skills/padc/SKILL.md](skills/padc/SKILL.md) so AI coding agents can operate `padc` headlessly with `--json`:

```powershell
npx skills add Khaym03/padc
```

Alternatively, copy the `skills/padc/` directory into your agent's skills directory (for example, `~/.gemini/config/skills/padc` or `.agents/skills/padc`).

## Desktop app development

The app lives in `cmd/padc-desktop` (Wails v3 and React) and its logic in `internal/desktop`. With Node.js 22 and [Task](https://taskfile.dev) installed:

```powershell
task desktop:run        # run it on Windows
task desktop:installer  # build the installer into build\
```

To try the interface in a browser on any system, build the frontend and run `CGO_ENABLED=0 go run -tags server ./cmd/padc-desktop`, then open <http://localhost:8080>.

## Attribution

The embedded Classic Robin Action Knowledge Base (`assets/kb/`) and regression probe corpus (`testdata/probe-corpus.json`) are derived from [JoeG592/pad-robin-action-kb](https://github.com/JoeG592/pad-robin-action-kb) by **Joe Green**, licensed under **CC BY 4.0**. See [assets/kb/LICENSE-CC-BY-4.0.txt](assets/kb/LICENSE-CC-BY-4.0.txt).
