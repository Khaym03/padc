import { describe, expect, it } from "vitest"

import type { Flow, Snapshot, Step } from "./api"
import { currentStep, nextStep, stepStatus, useData, useUI } from "./stores"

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
