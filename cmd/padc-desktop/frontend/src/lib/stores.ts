import { create } from "zustand"

import type { Bootstrap, Field, Flow, HotkeyStatus, Preferences, Snapshot, Step, TestRunProgress, UpdateStatus } from "./api"

export type Screen = "flow" | "tests" | "check" | "actions" | "connections" | "settings"

/** What Go last reported. The UI never computes states: it replaces this whole and draws it. */
interface DataStore {
  ready: boolean
  version: string
  preferences: Preferences
  cli: Bootstrap["cli"]
  hotkey: HotkeyStatus
  snapshot: Snapshot
  start: (b: Bootstrap) => void
  setSnapshot: (s: Snapshot) => void
  setPreferences: (p: Preferences) => void
  setHotkey: (h: HotkeyStatus) => void
}

function normalizeSnapshot(s: Snapshot): Snapshot {
  return {
    ...s,
    flows: (s.flows ?? []).map((f) => ({
      ...f,
      steps: (f.steps ?? []).map((st) => ({
        ...st,
        fields: st.fields ?? [],
      })),
      diagnostics: f.diagnostics ?? [],
      tests: f.tests ?? [],
      testsFailed: f.testsFailed ?? 0,
    })),
    detected: s.detected ?? [],
    connections: s.connections ?? [],
  }
}

export const useData = create<DataStore>()((set) => ({
  ready: false,
  version: "",
  preferences: { language: "es", theme: "system", subflow_scope: "global", onboarded: false },
  cli: { installed: false, path: "" },
  hotkey: { supported: false, enabled: false, combo: "" },
  snapshot: {
    revision: 0,
    flowsDir: "",
    flows: [],
    detected: [],
    connections: [],
    kb: { source: "", version: "", pad_build: "", action_count: 0 },
  },
  start: (b) =>
    set((cur) => {
      const incoming = normalizeSnapshot(b.snapshot)
      return {
        ready: true,
        version: b.version,
        preferences: b.preferences,
        cli: b.cli,
        hotkey: b.hotkey,
        // An event may have arrived while the first call was in flight.
        snapshot: incoming.revision >= cur.snapshot.revision ? incoming : cur.snapshot,
      }
    }),
  setSnapshot: (snapshot) =>
    set((cur) => (snapshot.revision > cur.snapshot.revision ? { snapshot: normalizeSnapshot(snapshot) } : cur)),
  setPreferences: (preferences) => set({ preferences }),
  setHotkey: (hotkey) => set({ hotkey }),
}))

export const useUpdate = create<UpdateStatus>()(() => ({ state: "idle", percent: 0 }))

export const useTestRun = create<TestRunProgress>()(() => ({ flow: "", running: false }))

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

export interface SavedWindowState {
  width: number
  height: number
  maximised: boolean
  wasPinned: boolean
}

export interface FlashEvent {
  stepKey: string
  index: number
  seq: number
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
  pinned: boolean
  compact: boolean
  savedWindow: SavedWindowState | null
  boundaryWarned: string | null
  lastFlash: FlashEvent | null
  go: (screen: Screen) => void
  openFlow: (name: string) => void
  selectStep: (step: Pick<Step, "key" | "start">) => void
  setField: (field: number) => void
  setOnlyPending: (v: boolean) => void
  setAdding: (v: boolean) => void
  markFieldCopied: (stepKey: string, field: number) => void
  setClipboard: (item: ClipboardItem | null) => void
  setPinned: (v: boolean) => void
  setCompact: (v: boolean) => void
  setSavedWindow: (s: SavedWindowState | null) => void
  setBoundaryWarned: (key: string | null) => void
  triggerFlash: (stepKey: string, index: number) => void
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
  pinned: false,
  compact: false,
  savedWindow: null,
  boundaryWarned: null,
  lastFlash: null,
  go: (screen) => set({ screen }),
  openFlow: (flow) => set({ flow, stepKey: "", field: 0, screen: "flow", adding: false, boundaryWarned: null }),
  selectStep: (s) => set({ stepKey: s.key, field: s.start, boundaryWarned: null }),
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
  setPinned: (pinned) => set({ pinned }),
  setCompact: (compact) => set({ compact }),
  setSavedWindow: (savedWindow) => set({ savedWindow }),
  setBoundaryWarned: (boundaryWarned) => set({ boundaryWarned }),
  triggerFlash: (stepKey, index) => set((cur) => ({ lastFlash: { stepKey, index, seq: (cur.lastFlash?.seq ?? 0) + 1 } })),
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

export function currentFlow(flows: Flow[] | null | undefined, name: string): Flow | undefined {
  const list = flows ?? []
  return list.find((f) => f.name === name) ?? list[0]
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

export type HotkeyAction =
  | { type: "none" }
  | { type: "advance"; nextStep: Step }
  | { type: "allDone" }
  | { type: "boundaryPause"; boundaryKey: string; field: Field; pos: number; total: number }
  | { type: "copy"; fieldIndex: number }

/** Decides what the global copy-next hotkey should do without silently crossing Input -> Output or overwriting clipboard on advance. */
export function planHotkeyAction(
  flow: Flow | undefined,
  step: Step | undefined,
  fieldIndex: number,
  boundaryWarned: string | null,
): HotkeyAction {
  if (!flow || !step) return { type: "none" }
  const status = stepStatus(step)
  if (status === "copied" || status === "applied" || status === "newer") {
    const next = nextStep(flow, step.key)
    return next ? { type: "advance", nextStep: next } : { type: "allDone" }
  }
  const idx = step.fields[fieldIndex] ? fieldIndex : step.start
  const field = step.fields[idx]
  if (!field) return { type: "none" }
  if (status === "conflict") {
    return { type: "copy", fieldIndex: step.start }
  }
  const boundaryKey = `${step.key}:${idx}`
  if (isSwitchingToOutputs(step, idx) && boundaryWarned !== boundaryKey) {
    const meta = fieldGroupMeta(step, idx)
    return { type: "boundaryPause", boundaryKey, field, pos: meta.pos, total: meta.total }
  }
  return { type: "copy", fieldIndex: idx }
}
