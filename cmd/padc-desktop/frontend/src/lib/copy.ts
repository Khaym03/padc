import { toast } from "sonner"

import { api, errorText, type Flow, type Step } from "./api"
import { translate, type T } from "./i18n"
import { currentFlow, currentStep, fieldGroupMeta, nextStep, planHotkeyAction, useData, useUI } from "./stores"

let copyingInFlight = false

function currentT(): T {
  const lang = useData.getState().preferences.language
  return (key, vars) => translate(lang, key, vars)
}

/** Copies one field of a step, updates the persistent clipboard banner, and advances within the step (never jumping to the next step). */
export async function copyStepField(flow: Flow, step: Step, fieldIndex: number, bootstrap = false): Promise<boolean> {
  if (copyingInFlight) return false
  const f = step.fields[fieldIndex]
  if (!f) return false

  const t = currentT()
  copyingInFlight = true
  try {
    const res = await api.copyField(step.key, fieldIndex, bootstrap)
    if (res.stubbed > 0) toast.warning(t("step.stubbed", { n: res.stubbed }))
    else if (res.issues) toast.warning(t("step.issues", { issues: res.issues }))

    const ui = useUI.getState()
    ui.markFieldCopied(step.key, fieldIndex)
    const meta = fieldGroupMeta(step, fieldIndex)
    ui.setClipboard({
      flow: flow.name,
      stepKey: step.key,
      stepName: step.name,
      stepKind: step.kind,
      fieldIndex,
      label: f.label,
      value: f.value,
      code: f.code,
      groupPos: meta.pos > 0 ? meta.pos : undefined,
      groupTotal: meta.total > 0 ? meta.total : undefined,
    })
    ui.setBoundaryWarned(null)
    ui.triggerFlash(step.key, fieldIndex)

    if (res.next >= 0) {
      useUI.setState({ stepKey: step.key, field: res.next })
      return true
    }
    // Stay on the current step so the title on screen always matches what's in the clipboard.
    useUI.setState({ stepKey: step.key, field: fieldIndex })
    if (!nextStep(flow, step.key)) {
      toast.success(t("step.allCopied"))
    }
    return true
  } catch (err) {
    toast.error(t("error.copy"), { description: errorText(err) })
    return false
  } finally {
    copyingInFlight = false
  }
}

/** Handles the opt-in global copy-next shortcut while PAD Designer has focus. */
export async function handleGlobalHotkey(): Promise<void> {
  const t = currentT()
  const flows = useData.getState().snapshot.flows
  const ui = useUI.getState()
  const flow = currentFlow(flows, ui.flow)
  const step = currentStep(flow, ui.stepKey)
  if (!flow || !step) return

  const idx = ui.stepKey === step.key && step.fields[ui.field] ? ui.field : step.start
  const action = planHotkeyAction(flow, step, idx, ui.boundaryWarned)
  switch (action.type) {
    case "boundaryPause":
      ui.setBoundaryWarned(action.boundaryKey)
      useUI.setState({ screen: "flow", stepKey: step.key, field: idx })
      toast.warning(
        t("hotkey.boundaryPause", {
          pos: action.pos,
          total: action.total,
          value: action.field.value,
          combo: useData.getState().hotkey.combo || "Ctrl+Shift+Space",
        }),
      )
      return
    case "advance":
      useUI.setState({ screen: "flow", stepKey: action.nextStep.key, field: action.nextStep.start, boundaryWarned: null })
      toast.info(t("hotkey.advanced", { name: action.nextStep.name }))
      return
    case "copy":
      useUI.setState({ screen: "flow" })
      await copyStepField(flow, step, action.fieldIndex, false)
      return
    case "allDone":
      toast.success(t("step.allCopied"))
      return
    case "none":
      return
  }
}
