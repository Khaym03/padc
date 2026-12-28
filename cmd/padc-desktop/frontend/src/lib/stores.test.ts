import { describe, expect, it } from "vitest"

import type { Flow, Snapshot, Step } from "./api"
import { currentStep, fieldGroupMeta, isSwitchingToOutputs, nextStep, stepStatus, useData, useUI } from "./stores"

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
