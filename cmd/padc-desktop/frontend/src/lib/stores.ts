import { create } from "zustand"

import type { Bootstrap, Flow, Preferences, Snapshot, Step, UpdateStatus } from "./api"

export type Screen = "flow" | "check" | "actions" | "connections" | "settings"

/** What Go last reported. The UI never computes states: it replaces this whole and draws it. */
interface DataStore {
  ready: boolean
  version: string
  preferences: Preferences
  cli: Bootstrap["cli"]
  snapshot: Snapshot
  start: (b: Bootstrap) => void
  setSnapshot: (s: Snapshot) => void
  setPreferences: (p: Preferences) => void
}

export const useData = create<DataStore>()((set) => ({
  ready: false,
  version: "",
  preferences: { language: "es", theme: "system", subflow_scope: "global", onboarded: false },
  cli: { installed: false, path: "" },
  snapshot: {
    revision: 0,
    flowsDir: "",
    flows: [],
    detected: [],
    connections: [],
    kb: { source: "", version: "", pad_build: "", action_count: 0 },
  },
  start: (b) =>
    set((cur) => ({
      ready: true,
      version: b.version,
      preferences: b.preferences,
      cli: b.cli,
      // An event may have arrived while the first call was in flight.
      snapshot: b.snapshot.revision >= cur.snapshot.revision ? b.snapshot : cur.snapshot,
    })),
  setSnapshot: (snapshot) => set((cur) => (snapshot.revision > cur.snapshot.revision ? { snapshot } : cur)),
  setPreferences: (preferences) => set({ preferences }),
}))

export const useUpdate = create<UpdateStatus>()(() => ({ state: "idle", percent: 0 }))

export interface ClipboardItem {
  flow: string
  stepKey: string
  stepName: string
  stepKind: Step["kind"]
  fieldIndex: number
  label: string
  value: string
  code: boolean
  groupPos?: number
  groupTotal?: number
}

/** What the user is looking at. */
interface UIStore {
  screen: Screen
  flow: string
  stepKey: string
  field: number
  onlyPending: boolean
  adding: boolean
  copiedFields: Record<string, number[]>
  clipboard: ClipboardItem | null
  go: (screen: Screen) => void
  openFlow: (name: string) => void
  selectStep: (step: Pick<Step, "key" | "start">) => void
  setField: (field: number) => void
  setOnlyPending: (v: boolean) => void
  setAdding: (v: boolean) => void
  markFieldCopied: (stepKey: string, field: number) => void
  setClipboard: (item: ClipboardItem | null) => void
}

export const useUI = create<UIStore>()((set) => ({
  screen: "flow",
  flow: "",
  stepKey: "",
  field: 0,
  onlyPending: false,
  adding: false,
  copiedFields: {},
  clipboard: null,
  go: (screen) => set({ screen }),
  openFlow: (flow) => set({ flow, stepKey: "", field: 0, screen: "flow", adding: false }),
  selectStep: (s) => set({ stepKey: s.key, field: s.start }),
  setField: (field) => set({ field }),
  setOnlyPending: (onlyPending) => set({ onlyPending }),
  setAdding: (adding) => set({ adding }),
  markFieldCopied: (stepKey, field) =>
    set((cur) => {
      const existing = cur.copiedFields[stepKey] ?? []
      if (existing.includes(field)) return cur
      return { copiedFields: { ...cur.copiedFields, [stepKey]: [...existing, field] } }
    }),
  setClipboard: (clipboard) => set({ clipboard }),
}))

export function fieldGroupMeta(
  step: Pick<Step, "fields">,
  fieldIndex: number,
): { group: "input" | "output" | "code" | "other"; pos: number; total: number } {
  const f = step.fields[fieldIndex]
  if (!f) return { group: "other", pos: 0, total: 0 }
  if (f.code) return { group: "code", pos: 1, total: 1 }
  if (f.label === "Input" || f.label === "Output") {
    const group = f.label === "Input" ? "input" : "output"
    let pos = 0
    let total = 0
    for (let i = 0; i < step.fields.length; i++) {
      if (step.fields[i].label === f.label) {
        total++
        if (i === fieldIndex) pos = total
      }
    }
    return { group, pos, total }
  }
  return { group: "other", pos: 0, total: 0 }
}

/** True when fieldIndex is the first non-synced Output and the step also has at least one Input. */
export function isSwitchingToOutputs(step: Pick<Step, "fields">, fieldIndex: number): boolean {
  const f = step.fields[fieldIndex]
  if (!f || f.label !== "Output" || f.status === "synced") return false
  const hasInput = step.fields.some((x) => x.label === "Input")
  if (!hasInput) return false
  const firstPendingOutput = step.fields.findIndex((x) => x.label === "Output" && x.status !== "synced")
  return firstPendingOutput === fieldIndex
}

export type StepStatus = "pending" | "copied" | "applied" | "newer" | "conflict"

export function stepStatus(s: Pick<Step, "state" | "copied">): StepStatus {
  if (s.copied) return "copied"
  switch (s.state) {
    case "SYNCED":
      return "applied"
    case "OUTDATED":
      return "newer"
    case "CONFLICT":
      return "conflict"
    default:
      return "pending"
  }
}

export function currentFlow(flows: Flow[], name: string): Flow | undefined {
  return flows.find((f) => f.name === name) ?? flows[0]
}

/** The selected step, or the first one left to do when it is gone or none was selected. */
export function currentStep(flow: Flow | undefined, key: string): Step | undefined {
  if (!flow) return undefined
  return flow.steps.find((s) => s.key === key) ?? flow.steps.find((s) => s.pending && !s.copied) ?? flow.steps[0]
}

/** The next step left to copy after key, wrapping around. */
export function nextStep(flow: Flow, key: string): Step | undefined {
  const at = flow.steps.findIndex((s) => s.key === key)
  const ordered = [...flow.steps.slice(at + 1), ...flow.steps.slice(0, Math.max(at, 0))]
  return ordered.find((s) => s.pending && !s.copied)
}
