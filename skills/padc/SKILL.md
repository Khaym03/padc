---
name: padc
description: >-
  Use padc headless CLI (--json) to inspect Power Automate Desktop Classic Robin flows,
  query the embedded Action Knowledge Base, generate compact AI context packs, and run
  3-layer validation before asking the user to clip/paste into PAD Designer.
---

# Operating `padc` as an AI Agent

`padc` is the companion CLI/TUI for **Classic Robin** (`$'''...'''`) Power Automate Desktop flows.
When working as an AI agent, **always use headless subcommands with `--json`**.

## Hard Rules

1. **Discover first, never launch the TUI.**
   Run `padc --version` and `padc --help` to confirm the installed surface.
   **Never** invoke bare `padc` without a subcommand (it is reserved for the human operator's TUI).
2. **Always pass `--json` and obey exit codes.**
   - `0`: success
   - `1`: domain or validation failure (for `check --json`, full `CheckReport` JSON is still written to `stdout`)
   - `2`: usage error (bad flags/arguments)
3. **Never write Robin actions from memory.**
   Act as a **template filler**: look up the exact `actionId`, `template`, `golden_example`,
   `enumValues`, `sibling_selectors`, and `error_handling` in the Action KB before editing.
4. **Never hand-edit `.pad/` or `sync-state.json`.**
   Only edit `Main.robin` and `subflows/*.robin`. Let `padc` manage `.pad/*`, `ui_controls.summary.json`,
   and `flow.summary.md`.

## Recommended Workflow

```powershell
# 1. Inspect available flows and sync status
padc status --json

# 2. Build a compact AI Context Pack grounded in the project's appmask & connections
padc context <flow>

# 3. Look up exact action templates before writing or modifying code
padc kb search "Excel" --module Excel --limit 10 --json
padc kb show Excel.LaunchExcel.LaunchAndOpen --json

# 4. Edit flows/<flow>/Main.robin or flows/<flow>/subflows/<name>.robin

# 5. Run 3-layer validation (SYNTAX + KB + REFS + STATIC) until 0 errors
padc check <flow> --json
```

## Fixing Common Validator Errors

- **`SYNTAX` layer (silent PAD rejections):** Escape apostrophes inside `$'''...'''` as `\'`, write `%%` for literal percent, never write `%var%` outside strings, never use PAD keywords (`From`, `To`, `Error`, `End`, ...) as bare variable or property names (`Mail['From']`).
- **`KB` layer:** Check `suggestion` for `sibling_selectors` hints when an argument does not exist on the selected variant, qualify enums as `Module.EnumType.Value`, and only use `ON ERROR` error names declared in `error_handling.errors`.
- **`REFS` layer:** Use exact `appmask['Screen']['Control']` / `imgrepo['Image']` names from `flow.summary.md` and `ui_controls.summary.json`. For cloud actions missing a connection, ask the user to copy one action in PAD Designer (`Ctrl+C`) and run `padc learn <flow>`.
- **Handoff to human:** Once `padc check <flow> --json` reports `"error_count": 0`, tell the user which subflow(s) are ready to clip (`padc clip <flow> <subflow>` or `y` in the TUI) and paste (`Ctrl+A`, `Ctrl+V`) into PAD Designer.
