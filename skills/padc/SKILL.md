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
   Only edit `Main.robin`, `subflows/*.robin`, and `flow.io.json`. Let `padc` manage `.pad/*`,
   `flow.meta.json`, `ui_controls.summary.json`, and `flow.summary.md`.

## Flow I/O & Subflow Contract (`flow.io.json`)

Whenever you create a flow or add/modify `Main` Input/Output variables or subflow descriptions,
create or update `flows/<flow>/flow.io.json`. `padc` merges it over `flow.meta.json` and
`subflows/*.robin` and displays it in TUI tab `[1 Flow]` as ordered steps (variables, subflows, `Main`) and via
`padc io <flow> --json`.

```json
{
  "description": "Short optional description of the flow",
  "inputs": [
    {
      "name": "InConfigPath",
      "external_name": "InConfigPath",
      "data_type": "Text",
      "optional": false,
      "default_value": "",
      "description": "Path to the local JSON configuration file"
    }
  ],
  "outputs": [
    {
      "name": "OutRunId",
      "data_type": "Text",
      "optional": false,
      "description": "Correlation ID for this run"
    }
  ],
  "subflows": [
    {
      "name": "SF_01_LoadConfig",
      "scope": "global",
      "description": "Loads and validates the local configuration file"
    }
  ]
}
```

- **Subflow scope is the user's choice; suggest `global`.** `padc io --json` reports their preference as
  `subflow_scope` (default `global`). Follow it for new subflows unless the user asks otherwise, and write it in `scope`.
  - `global`: subflows share every variable of the flow, so declare no `inputs`/`outputs` and keep variable names
    unique across the whole flow. The user only creates the subflow and pastes its code.
  - `local`: declare `inputs`/`outputs`; the user has to create each one by hand in PAD.
  - Never change the scope of an existing subflow unless the user asks.
- `data_type` and `optional` are only needed for `Main` `inputs`/`outputs` (not `subflows`).
- Never hand-edit `flow.meta.json`; it is overwritten by `padc export`.
- `padc io <flow> --json` returns the merged contract with sync states (`SYNCED`, `MODIFIED`, `NEW`).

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

- **`SYNTAX` layer (silent PAD rejections):** Escape apostrophes inside `$'''...'''` as `\'`, write `%%` for literal percent, never write `%var%` outside strings, never use PAD keywords (`From`, `To`, `Error`, `End`, ...) as bare variable or property names (`Mail['From']`), and avoid unary `NOT` (`unsupported-unary-not` — Classic Robin does not support unary `NOT` in `IF` / `ELSE IF` / `LOOP WHILE` / `SET`; use explicit `= False` / `<> True`, a boolean flag, or De Morgan `AND`/`OR`).
- **`KB` layer:** Check `suggestion` for `sibling_selectors` hints when an argument does not exist on the selected variant, qualify enums as `Module.EnumType.Value`, and only use `ON ERROR` error names declared in `error_handling.errors`.
- **`REFS` layer:** Use exact `appmask['Screen']['Control']` / `imgrepo['Image']` names from `flow.summary.md` and `ui_controls.summary.json`. For cloud actions missing a connection, ask the user to copy one action in PAD Designer (`Ctrl+C`) and run `padc learn <flow>`.
- **`STATIC` layer (runtime safety & Microsoft Static Analysis):**
  - `block-error-if-property-access`: in PAD Desktop runtime, `BLOCK / ON BLOCK ERROR` catches `SET`, whereas an `IF Obj['key']` with a missing key can abort the flow — extract the property first with `SET Tmp TO Obj['key']` inside `BLOCK`, or initialize `Obj` with default keys.
  - `empty-object-property-read`: always initialize input/output `CustomObject` variables with their expected default keys (`SET Obj TO { 'key': '' }`) instead of empty `{}` / `Variables.ConvertJsonToCustomObject Json: $'''{}'''` to avoid `VariablePropertyNotFound` at runtime.
- **Handoff to human:** Once `padc check <flow> --json` reports `"error_count": 0`, tell the user the flow is ready to apply: open it in TUI tab `[1 Flow]` and press `Enter` to copy each pending step in order (or `padc clip <flow> <subflow>` for a single unit), paste into PAD Designer (`Ctrl+A`, `Ctrl+V` for code), save, and press `e` to confirm.
