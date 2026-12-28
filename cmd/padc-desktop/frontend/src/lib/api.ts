import { Call, Events } from "@wailsio/runtime"

// Mirrors internal/desktop. TestFrontendCallsExist checks that every method name below exists in Go.

export type UnitState = "SYNCED" | "MODIFIED" | "CONFLICT" | "OUTDATED" | "NEW"
export type Scope = "global" | "local"
export type Language = "es" | "en"
export type Theme = "system" | "light" | "dark"

export interface Preferences {
  language: Language
  theme: Theme
  subflow_scope: Scope
  onboarded: boolean
}

export type FieldStatus = "" | "synced" | "missing" | "swapped" | "typo"

export interface ParamIssue {
  kind: "swapped" | "missing" | "extra" | "typo"
  direction: "input" | "output"
  name: string
  pad_name?: string
  pad_dir?: "input" | "output"
}

export interface PasteMistake {
  kind: "wrong_unit" | "appended"
  source_unit?: string
}

export interface Field {
  label: string
  value: string
  code: boolean
  ref: boolean
  status?: FieldStatus
  padName?: string
  padDir?: string
}

export interface Step {
  key: string
  kind: "variable" | "subflow" | "main"
  name: string
  direction?: "input" | "output"
  scope?: Scope
  padScope?: string
  scopeChanged?: boolean
  codeChanged?: boolean
  paramIssues?: ParamIssue[]
  mistake?: PasteMistake
  description?: string
  state: UnitState
  pending: boolean
  copied: boolean
  hasCode: boolean
  relPath?: string
  errors: number
  warnings: number
  start: number
  fields: Field[]
}

export interface Diagnostic {
  layer: string
  severity: "error" | "warning"
  file?: string
  unit?: string
  line?: number
  rule: string
  message: string
  suggestion?: string
  snippet?: string
}

export interface LocalRunInfo {
  run_id: string
  dir: string
  mod_time: string
  started_at: string
  error_gif_path?: string
}

export interface TestResultFile {
  schema_version?: number
  test_name: string
  test_id?: string
  target_flow_id?: string
  status: string
  passed: boolean
  cases_total?: number
  cases_passed?: number
  failed_case?: string
  error_message?: string
  duration_sec?: number
  finished_at?: string
  file_path?: string
}

export interface TestSubflowCall {
  line: number
  action_id: string
  flow_id: string
  flow_name?: string
  subflow_name?: string
}

export type TestStatus = "passed" | "failed" | "passed_inferred" | "never_run" | "triggered" | "timeout" | "error"

export interface TestCaseInfo {
  test_name: string
  test_id: string
  target_flow_id?: string
  target_flow_name?: string
  target_subflows?: string[]
  missing_subflows?: string[]
  lines: number
  mod_time: string
  has_reporter: boolean
  status: TestStatus
  status_source: string
  latest_result?: TestResultFile
  latest_run?: LocalRunInfo
}

export interface TestRunOutcome {
  test_name: string
  test_id: string
  target_flow_id?: string
  status: TestStatus
  status_source: string
  duration_sec?: number
  result?: TestResultFile
  run?: LocalRunInfo
  error?: string
  hint?: string
}

export interface TestRunReport {
  results_dir: string
  passed: boolean
  total: number
  passed_count: number
  failed_count: number
  timeout_count: number
  triggered_count: number
  results: TestRunOutcome[]
}

export interface TestScaffoldResult {
  test_name: string
  flow_name: string
  flow_id: string
  subflow_name: string
  results_dir: string
  result_path: string
  robin: string
  copied: boolean
  input_params?: string[]
  output_params?: string[]
  check_errors: number
  diagnostics?: Diagnostic[]
}

export interface TestPromptResult {
  title: string
  prompt: string
  copied: boolean
  bytes: number
}

export interface TestValidationResult {
  code: string
  valid: boolean
  error_count: number
  warning_count: number
  has_reporter: boolean
  copied: boolean
  calls?: TestSubflowCall[]
  diagnostics?: Diagnostic[]
}

export interface TestRunProgress {
  flow: string
  testId?: string
  running: boolean
  report?: TestRunReport
}

export interface Flow {
  name: string
  id: string
  dir: string
  description: string
  inPad: boolean
  state: UnitState
  pending: number
  errors: number
  warnings: number
  steps: Step[]
  diagnostics: Diagnostic[]
  tests: TestCaseInfo[]
  testsFailed: number
}

export interface DetectedFlow {
  id: string
  name: string
  named: boolean
  subflows: number
  modTime: string
  added: boolean
}

export interface Connection {
  ConnectorId: string
  DisplayName: string
  InternalId: string
  ConnectionDisplayName: string
}

export interface Snapshot {
  revision: number
  flowsDir: string
  flows: Flow[]
  detected: DetectedFlow[]
  connections: Connection[]
  kb: { source: string; version: string; pad_build: string; action_count: number }
  error?: string
}

export interface UpdateStatus {
  state: "idle" | "checking" | "downloading" | "ready" | "failed" | "disabled"
  version?: string
  percent: number
  error?: string
  checkedAt?: string
}

export interface HotkeyStatus {
  supported: boolean
  enabled: boolean
  combo: string
}

export interface Bootstrap {
  version: string
  preferences: Preferences
  snapshot: Snapshot
  update: UpdateStatus
  hotkey: HotkeyStatus
  cli: { installed: boolean; path: string; otherPath?: string }
}

export interface CopyResult {
  next: number
  issues: string
  stubbed: number
}

export interface AIFilePreview {
  path: string
  action: "create" | "update" | "unchanged"
  lines: number
}

export interface AIApplyPreview {
  flow: string
  files: AIFilePreview[]
}

export interface AIApplyResult {
  flow: string
  created: number
  updated: number
  unchanged: number
  files: string[]
}

export interface LearnReport {
  connections_learned: number
  screens_added: number
  controls_added: number
  images_added: number
}

export interface KBHit {
  action_id: string
  module: string
}

export interface KBAction {
  actionId: string
  module: string
  template: string
  golden_example: string
  input_params: { name: string; type: string; required: boolean; enumValues?: string[] }[] | null
  output_params: { name: string; type: string }[] | null
  sibling_selectors?: string[]
  error_handling?: { on_error: boolean; errors: string[] | null }
}

const call = <T>(method: string, ...args: unknown[]) =>
  Call.ByName(`github.com/Khaym03/padc/internal/desktop.API.${method}`, ...args) as Promise<T>

export const api = {
  start: () => call<Bootstrap>("Start"),
  savePreferences: (p: Preferences) => call<void>("SavePreferences", p),
  pickFlowsDir: (title: string) => call<string>("PickFlowsDir", title),
  openFlowFolder: (flow: string) => call<void>("OpenFlowFolder", flow),
  addFlow: (id: string, name: string) => call<string>("AddFlow", id, name),
  renameFlow: (flow: string, name: string) => call<string>("RenameFlow", flow, name),
  refresh: () => call<void>("Refresh"),
  usePAD: (key: string) => call<void>("UsePAD", key),
  copyField: (key: string, field: number, bootstrap: boolean) => call<CopyResult>("CopyField", key, field, bootstrap),
  code: (key: string) => call<string>("Code", key),
  learn: (flow: string) => call<LearnReport>("Learn", flow),
  flowModules: (flow: string) => call<string[]>("FlowModules", flow),
  copyContext: (flow: string, modules: string[]) => call<void>("CopyContext", flow, modules),
  saveContext: (flow: string, title: string, modules: string[]) => call<string>("SaveContext", flow, title, modules),
  clipboardText: () => call<string>("ClipboardText"),
  previewAIResponse: (flow: string, text: string) => call<AIApplyPreview>("PreviewAIResponse", flow, text),
  applyAIResponse: (flow: string, text: string) => call<AIApplyResult>("ApplyAIResponse", flow, text),
  copyText: (text: string) => call<void>("CopyText", text),
  kbModules: () => call<{ name: string; action_count: number }[]>("KBModules"),
  kbSearch: (query: string, module: string) => call<{ results: KBHit[] | null }>("KBSearch", query, module),
  kbShow: (id: string) => call<KBAction>("KBShow", id),
  kbUpdate: () => call<{ updated: boolean; new_version: string }>("KBUpdate"),
  checkForUpdates: () => call<UpdateStatus>("CheckForUpdates"),
  restartToUpdate: () => call<void>("RestartToUpdate"),
  openReleases: () => call<void>("OpenReleases"),
  setHotkey: (enabled: boolean) => call<HotkeyStatus>("SetHotkey", enabled),
  runFlowTests: (flow: string, testId: string) => call<TestRunReport>("RunFlowTests", flow, testId),
  scaffoldFlowTest: (flow: string, subflow: string) => call<TestScaffoldResult>("ScaffoldFlowTest", flow, subflow),
  copyTestFailurePrompt: (flow: string, testId: string) => call<TestPromptResult>("CopyTestFailurePrompt", flow, testId),
  copyWriteTestPrompt: (flow: string, subflow: string) => call<TestPromptResult>("CopyWriteTestPrompt", flow, subflow),
  validateTestClipboard: (text: string, copyClean: boolean) => call<TestValidationResult>("ValidateTestClipboard", text, copyClean),
  openTestGifFolder: (gifPath: string) => call<void>("OpenTestGifFolder", gifPath),
}

export function onSnapshot(fn: (s: Snapshot) => void) {
  return Events.On("padc:snapshot", (e) => fn(e.data as Snapshot))
}

export function onUpdate(fn: (s: UpdateStatus) => void) {
  return Events.On("padc:update", (e) => fn(e.data as UpdateStatus))
}

export function onHotkey(fn: () => void) {
  return Events.On("padc:hotkey", () => fn())
}

export function onTestRun(fn: (p: TestRunProgress) => void) {
  return Events.On("padc:test-run", (e) => fn(e.data as TestRunProgress))
}

/** Wails rejects with an Error whose message may be JSON; show only the readable part. */
export function errorText(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err)
  try {
    const parsed = JSON.parse(raw) as { message?: string }
    return parsed.message ?? raw
  } catch {
    return raw
  }
}
