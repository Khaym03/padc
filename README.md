# padc

`padc` is a Go CLI and TUI for collaborative **Classic Robin** development in **Power Automate Desktop** (PAD). It bridges an AI agent (headless `--json` commands for Action Knowledge Base lookup, validation, and context packs) with a human operator (clipboard packaging with `ControlRepository`, round-trip learning, and a Vim-first TUI).

> **Scope:** Classic Robin (`$'''...'''`) only. Power Fx is intentionally out of scope.

## Installation

### Install `padc`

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

## Attribution

The embedded Classic Robin Action Knowledge Base (`assets/kb/`) and regression probe corpus (`testdata/probe-corpus.json`) are derived from [JoeG592/pad-robin-action-kb](https://github.com/JoeG592/pad-robin-action-kb) by **Joe Green**, licensed under **CC BY 4.0**. See [assets/kb/LICENSE-CC-BY-4.0.txt](assets/kb/LICENSE-CC-BY-4.0.txt).
