import { describe, expect, it } from "vitest"

import type { Flow, Snapshot, Step } from "./api"
import { currentFlow, currentStep, fieldGroupMeta, isSwitchingToOutputs, nextStep, planHotkeyAction, stepStatus, useData, useUI } from "./stores"

const step = (key: string, over: Partial<Step> = {}): Step => ({
  key,
  kind: "subflow",
  name: key,
  state: "MODIFIED",
  pending: true,
  copied: false,
  hasCode: true,
  errors: 0,
  warnings: 0,
  start: 0,
  fields: [],
  ...over,
})
const applied = { state: "SYNCED", pending: false } as const
const flow = (steps: Step[]) => ({ name: "f", steps }) as Flow

describe("snapshots", () => {
  it("drops one that is older than the current", () => {
    const base = useData.getState().snapshot
    const snap = (revision: number, flowsDir: string): Snapshot => ({ ...base, revision, flowsDir })
    useData.getState().setSnapshot(snap(5, "new"))
    useData.getState().setSnapshot(snap(4, "old"))
    expect(useData.getState().snapshot.flowsDir).toBe("new")
  })

  it("normalizes null collections from backend snapshots and tolerates nullish flows in currentFlow", () => {
    const base = useData.getState().snapshot
    const nextRev = base.revision + 10
    useData.getState().start({
      version: "dev",
      preferences: useData.getState().preferences,
      cli: useData.getState().cli,
      hotkey: useData.getState().hotkey,
      update: { state: "idle", percent: 0 },
      snapshot: {
        ...base,
        revision: nextRev,
        flows: null as unknown as Flow[],
        detected: null as unknown as Snapshot["detected"],
        connections: null as unknown as Snapshot["connections"],
      },
    })
    const started = useData.getState().snapshot
    expect(started.flows).toEqual([])
    expect(started.detected).toEqual([])
    expect(started.connections).toEqual([])

    useData.getState().setSnapshot({
      ...started,
      revision: nextRev + 1,
      flows: null as unknown as Flow[],
      detected: null as unknown as Snapshot["detected"],
      connections: null as unknown as Snapshot["connections"],
    })
    const updated = useData.getState().snapshot
    expect(updated.flows).toEqual([])
    expect(updated.detected).toEqual([])
    expect(updated.connections).toEqual([])

    expect(currentFlow(null, "")).toBeUndefined()
    expect(currentFlow(undefined, "f")).toBeUndefined()
    expect(currentFlow([], "f")).toBeUndefined()
  })

  it("defaults nullish flow tests and testsFailed", () => {
    const base = useData.getState().snapshot
    const nextRev = base.revision + 5
    useData.getState().setSnapshot({
      ...base,
      revision: nextRev,
      flows: [{ name: "f", id: "1", dir: "", description: "", inPad: true, state: "SYNCED", pending: 0, errors: 0, warnings: 0, steps: [], diagnostics: [], tests: null as unknown as Flow["tests"], testsFailed: undefined as unknown as number }],
    })
    const fl = useData.getState().snapshot.flows[0]
    expect(fl.tests).toEqual([])
    expect(fl.testsFailed).toBe(0)
  })
})

describe("steps", () => {
  it("shows a copied conflict as copied, and as a conflict again if it changes", () => {
    expect(stepStatus({ state: "CONFLICT", copied: true })).toBe("copied")
    expect(stepStatus({ state: "CONFLICT", copied: false })).toBe("conflict")
  })

  it("opens at the first step left to do", () => {
    expect(currentStep(flow([step("a", applied), step("b", { copied: true }), step("c")]), "")?.key).toBe("c")
    expect(currentStep(flow([step("a", applied)]), "gone")?.key).toBe("a")
  })

  it("advances past applied and copied steps, wrapping around", () => {
    const f = flow([step("a"), step("b", applied), step("c"), step("d", { copied: true })])
    expect(nextStep(f, "a")?.key).toBe("c")
    expect(nextStep(f, "c")?.key).toBe("a")
    expect(nextStep(flow([step("a")]), "a")).toBeUndefined()
  })
})

describe("copiedFields", () => {
  it("marks fields as copied idempotently and per step key", () => {
    useUI.setState({ copiedFields: {} })
    const { markFieldCopied } = useUI.getState()

    markFieldCopied("flow/sub/a", 0)
    markFieldCopied("flow/sub/a", 2)
    markFieldCopied("flow/sub/a", 0)
    markFieldCopied("flow/sub/b", 1)

    expect(useUI.getState().copiedFields).toEqual({
      "flow/sub/a": [0, 2],
      "flow/sub/b": [1],
    })
  })
})

describe("clipboard and field grouping helpers", () => {
  it("tracks clipboard item independently of selected step", () => {
    useUI.getState().setClipboard({
      flow: "Orders",
      stepKey: "orders/1//sf_a",
      stepName: "SF_A",
      stepKind: "subflow",
      fieldIndex: 2,
      label: "Input",
      value: "Env",
      code: false,
      groupPos: 1,
      groupTotal: 2,
    })
    useUI.getState().selectStep({ key: "orders/1//sf_b", start: 0 })
    expect(useUI.getState().clipboard?.stepName).toBe("SF_A")
    expect(useUI.getState().stepKey).toBe("orders/1//sf_b")
  })

  it("computes 1-based group positions and detects switching to outputs", () => {
    const s = step("SF_Local", {
      fields: [
        { label: "Name", value: "SF_Local", code: false, ref: false, status: "synced" },
        { label: "Scope", value: "Local", code: false, ref: true, status: "synced" },
        { label: "Input", value: "Cfg", code: false, ref: false },
        { label: "Input", value: "Env", code: false, ref: false },
        { label: "Output", value: "Ok", code: false, ref: false, status: "synced" },
        { label: "Output", value: "Result", code: false, ref: false },
        { label: "Output", value: "Err", code: false, ref: false },
        { label: "Code", value: "", code: true, ref: false },
      ],
    })

    expect(fieldGroupMeta(s, 0)).toEqual({ group: "other", pos: 0, total: 0 })
    expect(fieldGroupMeta(s, 2)).toEqual({ group: "input", pos: 1, total: 2 })
    expect(fieldGroupMeta(s, 3)).toEqual({ group: "input", pos: 2, total: 2 })
    expect(fieldGroupMeta(s, 5)).toEqual({ group: "output", pos: 2, total: 3 })
    expect(fieldGroupMeta(s, 7)).toEqual({ group: "code", pos: 1, total: 1 })

    expect(isSwitchingToOutputs(s, 3)).toBe(false)
    expect(isSwitchingToOutputs(s, 4)).toBe(false) // synced output skipped
    expect(isSwitchingToOutputs(s, 5)).toBe(true) // first pending output with inputs present
    expect(isSwitchingToOutputs(s, 6)).toBe(false) // second pending output

    const outOnly = step("SF_OutOnly", {
      fields: [
        { label: "Output", value: "Result", code: false, ref: false },
      ],
    })
    expect(isSwitchingToOutputs(outOnly, 0)).toBe(false)
  })
})

describe("planHotkeyAction", () => {
  const localStep = step("SF_Local", {
    fields: [
      { label: "Name", value: "SF_Local", code: false, ref: false, status: "synced" },
      { label: "Input", value: "Cfg", code: false, ref: false },
      { label: "Output", value: "Result", code: false, ref: false },
      { label: "Code", value: "", code: true, ref: false },
    ],
  })

  it("copies normal pending fields and pauses once at Input -> Output boundary", () => {
    const f = flow([localStep])
    expect(planHotkeyAction(f, localStep, 1, null)).toEqual({ type: "copy", fieldIndex: 1 })

    const pause = planHotkeyAction(f, localStep, 2, null)
    expect(pause).toMatchObject({ type: "boundaryPause", boundaryKey: "SF_Local:2", pos: 1, total: 1 })

    // Second press after warning proceeds to copy Output 1.
    expect(planHotkeyAction(f, localStep, 2, "SF_Local:2")).toEqual({ type: "copy", fieldIndex: 2 })
  })

  it("advances to the next pending step without overwriting clipboard when current step is copied", () => {
    const done = step("SF_A", { copied: true })
    const next = step("SF_B")
    const f = flow([done, next])
    expect(planHotkeyAction(f, done, 0, null)).toEqual({ type: "advance", nextStep: next })
    expect(planHotkeyAction(flow([done]), done, 0, null)).toEqual({ type: "allDone" })
  })
})
