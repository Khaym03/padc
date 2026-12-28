import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ClipboardCheck,
  ClipboardPaste,
  Code2,
  Copy,
  Ellipsis,
  FolderOpen,
  GraduationCap,
  Keyboard,
  Loader2,
  Pencil,
  Play,
  RefreshCw,
  Sparkles,
} from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { CodeBlock } from "@/components/code-block"
import { ContextDialog } from "@/components/context-dialog"
import { DetectFlows } from "@/components/detect"
import { ImportAIDialog } from "@/components/import-ai-dialog"
import { StatusIcon, StatusLabel } from "@/components/status"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { api, errorText, type Field, type Flow, type ParamIssue, type Step } from "@/lib/api"
import { copyStepField } from "@/lib/copy"
import { fieldLabel, fieldValue, problemsText, useT, type T } from "@/lib/i18n"
import {
  currentFlow,
  currentStep,
  fieldGroupMeta,
  isSwitchingToOutputs,
  nextStep,
  stepStatus,
  useData,
  useTestRun,
  useUI,
  type ClipboardItem,
} from "@/lib/stores"
import { cn } from "@/lib/utils"

export function FlowScreen() {
  const t = useT()
  const flows = useData((s) => s.snapshot.flows)
  const { flow: name, stepKey, adding, compact } = useUI()
  const flow = currentFlow(flows, name)
  const step = currentStep(flow, stepKey)

  if (!flow || adding) {
    return (
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto grid max-w-lg gap-6 px-6 py-10">
          <h1 className="text-xl font-semibold">{t(flow ? "flow.add" : "wizard.pad")}</h1>
          <DetectFlows onAdded={(folder) => useUI.getState().openFlow(folder)} />
          {flow && (
            <Button variant="ghost" className="justify-self-start" onClick={() => useUI.getState().setAdding(false)}>
              {t("common.back")}
            </Button>
          )}
        </div>
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {compact ? <CompactStepBar flow={flow} selected={step} /> : <FlowToolbar flow={flow} />}
      <ClipboardBanner flow={flow} activeStep={step} />
      <SyncedTestsBanner flow={flow} compact={compact} />
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        {!compact && <StepList flow={flow} selected={step} />}
        {step && <StepDetail key={step.key} flow={flow} step={step} compact={compact} />}
      </div>
    </div>
  )
}

function SyncedTestsBanner({ flow, compact }: { flow: Flow; compact: boolean }) {
  const t = useT()
  const testRun = useTestRun()
  const tests = flow.tests ?? []
  if (flow.pending !== 0 || tests.length === 0) return null

  const running = testRun.running && testRun.flow === flow.name
  const failed = flow.testsFailed ?? 0
  const firstFailed = tests.find((tc) => tc.status === "failed" || tc.status === "error" || tc.status === "timeout")

  const runAll = async () => {
    try {
      const rep = await api.runFlowTests(flow.name, "")
      toast[rep.passed ? "success" : "error"](
        t("tests.runDone", { passed: rep.passed_count, failed: rep.failed_count + rep.timeout_count }),
      )
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }

  const copyFailure = async () => {
    if (!firstFailed) return
    try {
      await api.copyTestFailurePrompt(flow.name, firstFailed.test_id)
      toast.success(t("tests.copyFailure.done"))
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    }
  }

  return (
    <div
      className={cn(
        "flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-1.5 text-xs",
        failed > 0 ? "bg-destructive/10 border-destructive/30" : "bg-applied/10 border-applied/30",
      )}
    >
      <span className={cn("font-medium", failed > 0 ? "text-destructive" : "text-applied")}>
        {failed > 0
          ? t("tests.banner.failed", { failed, total: tests.length })
          : t("tests.banner.ready", { n: tests.length })}
      </span>
      <div className="ml-auto flex items-center gap-1.5">
        <Button size="sm" variant="secondary" className="h-6 px-2 text-xs" disabled={running} onClick={() => void runAll()}>
          {running ? <Loader2 className="size-3! animate-spin" /> : <Play className="size-3!" />}
          {running ? t("tests.running") : t("tests.banner.run")}
        </Button>
        {failed > 0 && firstFailed && !compact && (
          <Button size="sm" variant="outline" className="h-6 px-2 text-xs" onClick={() => void copyFailure()}>
            <Sparkles className="size-3!" />
            {t("tests.copyFailure")}
          </Button>
        )}
        {!compact && (
          <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={() => useUI.getState().go("tests")}>
            {t("tests.banner.open")}
          </Button>
        )}
      </div>
    </div>
  )
}

function CompactStepBar({ flow, selected }: { flow: Flow; selected?: Step }) {
  const t = useT()
  const hotkey = useData((s) => s.hotkey)
  const left = flow.steps.filter((s) => s.pending && !s.copied).length
  const idx = selected ? flow.steps.findIndex((s) => s.key === selected.key) : -1
  const prev = idx > 0 ? flow.steps[idx - 1] : undefined
  const next = idx >= 0 && idx < flow.steps.length - 1 ? flow.steps[idx + 1] : undefined

  return (
    <div className="bg-chrome/50 flex shrink-0 items-center gap-1 border-b px-2 py-1.5">
      <Button
        variant="ghost"
        size="icon"
        className="size-7 shrink-0"
        disabled={!prev}
        aria-label={t("compact.prev")}
        title={t("compact.prev")}
        onClick={() => prev && useUI.getState().selectStep(prev)}
      >
        <ChevronLeft className="size-4" />
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" className="h-7 min-w-0 flex-1 justify-between gap-1.5 px-2 text-xs" aria-label={t("compact.pickStep")}>
            <span className="flex min-w-0 items-center gap-1.5">
              {selected && <StatusIcon status={stepStatus(selected)} />}
              <span className="truncate font-medium">{selected?.name ?? flow.name}</span>
            </span>
            <ChevronDown className="text-muted-foreground size-3.5 shrink-0" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-72 w-72 overflow-y-auto">
          {flow.steps.map((s) => {
            const st = stepStatus(s)
            return (
              <DropdownMenuItem key={s.key} onSelect={() => useUI.getState().selectStep(s)}>
                <StatusIcon status={st} />
                <span className={cn("min-w-0 flex-1 truncate", st === "applied" && "text-muted-foreground")}>{s.name}</span>
                {s.scope === "local" && <span className="text-muted-foreground text-[10px]">{t("scope.local")}</span>}
              </DropdownMenuItem>
            )
          })}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        variant="ghost"
        size="icon"
        className="size-7 shrink-0"
        disabled={!next}
        aria-label={t("compact.next")}
        title={t("compact.next")}
        onClick={() => next && useUI.getState().selectStep(next)}
      >
        <ChevronRight className="size-4" />
      </Button>
      {hotkey.enabled ? (
        <span
          className="bg-input-surface text-input-accent border-input-border inline-flex h-7 shrink-0 items-center gap-1 rounded border px-1.5 font-mono text-[10px] font-semibold"
          title={t("hotkey.armed", { combo: hotkey.combo || "Ctrl+Shift+Space" })}
        >
          <Keyboard className="size-3" />
          <span className="sr-only">{t("hotkey.armed", { combo: hotkey.combo || "Ctrl+Shift+Space" })}</span>
        </span>
      ) : (
        left > 0 && <span className="text-muted-foreground shrink-0 px-1 text-[11px] tabular-nums">{t("compact.left", { n: left })}</span>
      )}
    </div>
  )
}

function ClipboardBanner({ flow, activeStep }: { flow: Flow; activeStep?: Step }) {
  const t = useT()
  const item = useUI((s) => s.clipboard)
  const lastFlash = useUI((s) => s.lastFlash)
  if (!item) return null

  const otherStep = item.stepKey !== activeStep?.key || item.flow !== flow.name
  const cue = clipboardCue(t, item)
  const badge = clipboardBadge(t, item)
  const badgeClass =
    item.label === "Input"
      ? "bg-input-surface text-input-accent border-input-border"
      : item.label === "Output"
        ? "bg-output-surface text-output-accent border-output-border"
        : item.code
          ? "bg-primary text-primary-foreground border-transparent"
          : "bg-muted text-foreground border-border"

  const jumpBack = () => {
    const flows = useData.getState().snapshot.flows
    const targetFlow = flows.find((f) => f.name === item.flow)
    const targetStep = targetFlow?.steps.find((s) => s.key === item.stepKey)
    if (targetFlow && targetStep) {
      if (targetFlow.name !== flow.name) useUI.getState().openFlow(targetFlow.name)
      useUI.setState({ stepKey: targetStep.key, field: item.fieldIndex })
    }
  }

  return (
    <div
      role="status"
      aria-live="polite"
      className={cn(
        "relative flex shrink-0 flex-wrap items-center gap-x-2.5 gap-y-1 overflow-hidden border-b px-3 py-1.5 text-xs",
        otherStep ? "bg-pending/10 border-pending/30" : "bg-muted/60",
      )}
    >
      {lastFlash && <span key={lastFlash.seq} aria-hidden="true" className="field-copy-flash pointer-events-none absolute inset-0" />}
      <span className="text-muted-foreground flex items-center gap-1.5 font-medium">
        <ClipboardCheck className="size-3.5 shrink-0" />
        <span className="max-sm:sr-only">{t("clipboard.now")}</span>
      </span>
      <span className={cn("inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-semibold tracking-wide uppercase", badgeClass)}>
        {item.label === "Input" && <ArrowRight className="size-3" />}
        {item.label === "Output" && <ArrowLeft className="size-3" />}
        {badge}
      </span>
      <span className="selectable font-mono text-xs font-semibold break-all">{item.code ? item.stepName : item.value}</span>
      <span className="text-muted-foreground">{cue}</span>
      {otherStep && (
        <span className="ml-auto flex items-center gap-2">
          <span className="text-pending inline-flex items-center gap-1 font-medium">
            <AlertTriangle className="size-3.5" />
            {t("clipboard.otherStep")}
          </span>
          <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={jumpBack}>
            {t("clipboard.goToStep", { name: item.stepName })}
          </Button>
        </span>
      )}
    </div>
  )
}

function clipboardBadge(t: T, item: ClipboardItem): string {
  if (item.code) return fieldLabel(t, "Code")
  const base = fieldLabel(t, item.label)
  if ((item.label === "Input" || item.label === "Output") && item.groupTotal && item.groupTotal > 0) {
    return `${base} ${item.groupPos}/${item.groupTotal}`
  }
  return base
}

function clipboardCue(t: T, item: ClipboardItem): string {
  if (item.code) return t("clipboard.pasteCode", { name: item.stepName })
  if (item.label === "Input") return t("clipboard.pasteInInputs")
  if (item.label === "Output") return t("clipboard.pasteInOutputs")
  return t("clipboard.pasteField", { field: fieldLabel(t, item.label) })
}

function StepList({ flow, selected }: { flow: Flow; selected?: Step }) {
  const t = useT()
  const onlyPending = useUI((s) => s.onlyPending)
  const left = flow.steps.filter((s) => s.pending && !s.copied).length
  const summary = left > 1 ? t("flow.left", { n: left }) : left === 1 ? t("flow.left.one") : t(flow.pending ? "flow.waiting" : "flow.upToDate")
  const shown = flow.steps.filter((s) => !onlyPending || s.pending)

  return (
    <section className="flex max-h-[42%] min-h-0 shrink-0 flex-col border-b lg:max-h-none lg:w-80 lg:border-r lg:border-b-0">
      <header className="flex items-center gap-2 px-4 py-2">
        <p className="min-w-0 flex-1 truncate font-medium" aria-live="polite">
          {summary}
        </p>
        <label className="text-muted-foreground flex items-center gap-2 text-xs">
          {t("flow.pendingOnly")}
          <Switch checked={onlyPending} onCheckedChange={useUI.getState().setOnlyPending} />
        </label>
      </header>
      {!flow.inPad && <p className="text-muted-foreground border-y px-4 py-2 text-xs">{t("flow.notInPad")}</p>}
      <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
        {shown.length === 0 && <p className="text-muted-foreground px-2 py-3">{t("flow.noSteps")}</p>}
        {(["variable", "subflow", "main"] as const).map((kind) => {
          const steps = shown.filter((s) => s.kind === kind)
          if (steps.length === 0) return null
          return (
            <div key={kind} className="mt-2">
              <h2 className="text-muted-foreground px-2 py-1 text-xs">{t(`group.${kind}`)}</h2>
              <ul>
                {steps.map((s) => (
                  <li key={s.key}>
                    <StepRow step={s} selected={s.key === selected?.key} />
                  </li>
                ))}
              </ul>
            </div>
          )
        })}
      </div>
    </section>
  )
}

function StepRow({ step, selected }: { step: Step; selected: boolean }) {
  const t = useT()
  const status = stepStatus(step)
  const hasAlert = Boolean(step.mistake) || (step.paramIssues?.length ?? 0) > 0
  const ref = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (selected) ref.current?.scrollIntoView({ block: "nearest" })
  }, [selected])

  return (
    <button
      ref={ref}
      type="button"
      aria-current={selected || undefined}
      onClick={() => useUI.getState().selectStep(step)}
      className={cn("flex h-8 w-full items-center gap-2 rounded-md px-2 text-left", selected ? "bg-accent" : "hover:bg-accent/60")}
    >
      <StatusIcon status={status} />
      <span className="sr-only">{t(`status.${status}`)}</span>
      <span className={cn("min-w-0 flex-1 truncate", status === "applied" && "text-muted-foreground")}>{step.name}</span>
      {step.scope === "local" && <span className="text-muted-foreground text-xs">{t("scope.local")}</span>}
      {hasAlert && (
        <AlertTriangle
          className={cn("size-3.5 shrink-0", step.mistake ? "text-destructive" : "text-output-accent")}
          aria-label={step.mistake ? t(`mistake.${step.mistake.kind === "wrong_unit" ? "wrongUnit" : "appended"}.title`) : t("params.title")}
        />
      )}
      {step.errors > 0 && <span className="bg-destructive size-1.5 rounded-full" title={problemsText(t, step.errors, 0)} />}
    </button>
  )
}

function guide(t: T, s: Step): string[] {
  const status = stepStatus(s)
  if (status !== "pending") return [t(`guide.${status}`)]
  if (s.kind === "variable") {
    if (s.state === "MODIFIED") return [t("guide.variable.edit")]
    return [t("guide.variable.new", { direction: t(s.direction === "output" ? "guide.output" : "guide.input") })]
  }
  if (s.kind === "subflow" && s.state === "NEW") {
    const create = t(s.scope === "local" ? "guide.create.local" : "guide.create.global")
    return [create, t(s.hasCode ? "guide.paste.new" : "guide.noCode")]
  }
  if (s.scopeChanged && s.scope) {
    return [t("guide.scope", { scope: t(`scope.${s.scope}`) }), t("guide.paste", { name: s.name })]
  }
  if ((s.paramIssues?.length ?? 0) > 0) {
    return [t(s.codeChanged ? "guide.params.andCode" : "guide.params.only")]
  }
  return [t("guide.paste", { name: s.name })]
}

function StepDetail({ flow, step, compact }: { flow: Flow; step: Step; compact: boolean }) {
  const t = useT()
  const { stepKey, field: chosen } = useUI()
  const copied = useUI((s) => s.copiedFields[step.key])
  const lastFlash = useUI((s) => s.lastFlash)
  const boundaryWarned = useUI((s) => s.boundaryWarned)
  const hotkeyCombo = useData((s) => s.hotkey.combo || "Ctrl+Shift+Space")
  const [confirming, setConfirming] = useState(false)
  const [showCode, setShowCode] = useState(false)
  const status = stepStatus(step)
  const index = stepKey === step.key && step.fields[chosen] ? chosen : step.start
  const field = step.fields[index]
  const instructions = guide(t, step)
  const upcoming = nextStep(flow, step.key)
  const flash = lastFlash?.stepKey === step.key ? { index: lastFlash.index, seq: lastFlash.seq } : null
  const isBoundaryPaused = boundaryWarned === `${step.key}:${index}`

  const copy = (i: number, bootstrap = false) => copyStepField(flow, step, i, bootstrap)

  const usePAD = async () => {
    setConfirming(false)
    try {
      await api.usePAD(step.key)
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }

  return (
    <section className="min-h-0 min-w-0 flex-1 overflow-y-auto" aria-label={step.name}>
      <div className={cn("grid w-full grid-cols-1", compact ? "gap-3 p-3.5" : "gap-5 p-6")}>
        <header className="grid gap-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className={cn("selectable min-w-0 font-semibold break-words", compact ? "text-base" : "text-lg")}>{step.name}</h1>
            <StatusLabel status={status} />
          </div>
          <p className="text-muted-foreground text-xs">
            {t(step.kind === "variable" ? (step.direction === "output" ? "kind.output" : "kind.input") : `kind.${step.kind}`)}
            {step.scope && ` · ${t(`scope.${step.scope}`)}`}
          </p>
          {!compact && step.description && step.kind !== "variable" && <p className="selectable mt-1">{step.description}</p>}
        </header>

        {instructions.length > 1 ? (
          <ol className={cn("grid list-decimal gap-1 pl-5", compact && "text-xs")}>
            {instructions.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ol>
        ) : (
          <p className={cn(compact && "text-xs")}>{instructions[0]}</p>
        )}

        {step.mistake && <MistakeCallout step={step} />}
        {(step.paramIssues?.length ?? 0) > 0 && <ParamIssuesCallout issues={step.paramIssues!} />}

        <div className="flex flex-wrap items-center gap-2">
          {status === "conflict" ? (
            <>
              <Button className={cn(compact && "w-full justify-center")} onClick={() => void copy(step.start)}>
                <Copy />
                {t("step.keepLocal")}
              </Button>
              {step.hasCode && (
                <Button variant="outline" className={cn(compact && "w-full justify-center")} onClick={() => setConfirming(true)}>
                  {t("step.usePad")}
                </Button>
              )}
            </>
          ) : status === "copied" ? (
            <>
              {upcoming && (
                <Button size="lg" className={cn(compact && "w-full justify-center")} onClick={() => useUI.getState().selectStep(upcoming)}>
                  {t("step.nextStep", { name: upcoming.name })}
                </Button>
              )}
              {step.hasCode && (
                <Button variant="outline" className={cn(compact && "w-full justify-center")} onClick={() => void copy(step.fields.length - 1)}>
                  <Copy />
                  {t("step.copyAgain")}
                </Button>
              )}
            </>
          ) : status === "pending" && field ? (
            <PrimaryCopyButton step={step} index={index} field={field} compact={compact} onCopy={() => void copy(index)} />
          ) : (
            step.hasCode && (
              <Button variant="outline" className={cn(compact && "w-full justify-center")} onClick={() => void copy(step.fields.length - 1)}>
                <Copy />
                {t("step.copyAgain")}
              </Button>
            )
          )}
          {step.hasCode && step.pending && step.errors > 0 && (
            <Button variant="ghost" title={t("step.bootstrap.hint")} onClick={() => void copy(step.fields.length - 1, true)}>
              {t("step.bootstrap")}
            </Button>
          )}
          {step.errors + step.warnings > 0 && (
            <Button variant="link" className="text-muted-foreground px-1" onClick={() => useUI.getState().go("check")}>
              {problemsText(t, step.errors, step.warnings)}
            </Button>
          )}
        </div>

        {isBoundaryPaused && (
          <p role="alert" className="border-output-border bg-output-surface text-output-accent flex items-center gap-2 rounded-md border px-3 py-2 text-xs font-medium">
            <AlertTriangle className="size-3.5 shrink-0" />
            {t("hotkey.boundaryBanner", { combo: hotkeyCombo })}
          </p>
        )}

        <Fields step={step} active={status === "pending" ? index : -1} copied={copied} flash={flash} onCopy={(i) => void copy(i)} />
        {step.hasCode &&
          (compact ? (
            <div className="grid gap-2">
              <Button variant="ghost" size="sm" className="justify-self-start px-2 text-xs" onClick={() => setShowCode((v) => !v)}>
                <Code2 className="size-3.5" />
                {t(showCode ? "compact.hideCode" : "compact.showCode")}
              </Button>
              {showCode && <Preview step={step} />}
            </div>
          ) : (
            <Preview step={step} />
          ))}
      </div>

      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent>
          <DialogTitle>{t("step.usePad.title")}</DialogTitle>
          <DialogDescription>{t("step.usePad.body", { name: step.name })}</DialogDescription>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="ghost">{t("common.cancel")}</Button>
            </DialogClose>
            <Button variant="destructive" onClick={() => void usePAD()}>
              {t("step.usePad.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}

function PrimaryCopyButton({
  step,
  index,
  field,
  compact,
  onCopy,
}: {
  step: Step
  index: number
  field: Field
  compact: boolean
  onCopy: () => void
}) {
  const t = useT()
  const width = compact ? "w-full justify-center text-center" : ""
  if (field.code) {
    return (
      <Button size="lg" className={width} onClick={onCopy}>
        <Copy />
        {t("step.copyCode", { name: step.name })}
      </Button>
    )
  }

  const meta = fieldGroupMeta(step, index)
  if (field.label === "Input") {
    return (
      <Button
        size="lg"
        className={cn("border-input-border bg-input-surface text-input-accent hover:bg-input-surface/80 border font-semibold", width)}
        variant="outline"
        onClick={onCopy}
      >
        <ArrowRight />
        {t("step.copyParam", { dir: fieldLabel(t, "Input"), pos: meta.pos, total: meta.total, value: field.value })}
      </Button>
    )
  }
  if (field.label === "Output") {
    const switching = isSwitchingToOutputs(step, index)
    return (
      <Button
        size="lg"
        className={cn("border-output-border bg-output-surface text-output-accent hover:bg-output-surface/80 border font-semibold", width)}
        variant="outline"
        onClick={onCopy}
      >
        <ArrowLeft />
        {switching
          ? t("step.switchToOutputs", { pos: meta.pos, total: meta.total, value: field.value })
          : t("step.copyParam", { dir: fieldLabel(t, "Output"), pos: meta.pos, total: meta.total, value: field.value })}
      </Button>
    )
  }

  return (
    <Button size="lg" className={width} onClick={onCopy}>
      <Copy />
      {t("step.copyValue", { field: fieldLabel(t, field.label), value: field.value })}
    </Button>
  )
}

function MistakeCallout({ step }: { step: Step }) {
  const t = useT()
  const mistake = step.mistake
  if (!mistake) return null
  const isWrong = mistake.kind === "wrong_unit"
  return (
    <div role="alert" className="border-destructive/40 bg-destructive/10 text-destructive grid gap-1 rounded-md border px-3.5 py-2.5 text-sm">
      <p className="flex items-center gap-2 font-semibold">
        <AlertTriangle className="size-4 shrink-0" />
        {t(isWrong ? "mistake.wrongUnit.title" : "mistake.appended.title")}
      </p>
      <p className="text-foreground/90 text-xs">
        {isWrong
          ? t("mistake.wrongUnit.body", { name: step.name, source: mistake.source_unit ?? "" })
          : t("mistake.appended.body", { name: step.name })}
      </p>
    </div>
  )
}

function ParamIssuesCallout({ issues }: { issues: ParamIssue[] }) {
  const t = useT()
  const dirText = (dir: "input" | "output") => t(dir === "output" ? "params.dir.output" : "params.dir.input")
  const hasSwap = issues.some((i) => i.kind === "swapped")
  return (
    <div
      role="alert"
      className={cn(
        "grid gap-1.5 rounded-md border px-3.5 py-2.5 text-xs",
        hasSwap ? "border-output-border bg-output-surface" : "border-pending/40 bg-pending/10",
      )}
    >
      <p className="text-output-accent flex items-center gap-2 text-sm font-semibold">
        <AlertTriangle className="size-4 shrink-0" />
        {t("params.title")}
      </p>
      <ul className="grid gap-1 pl-6">
        {issues.map((iss, i) => {
          const dir = dirText(iss.direction)
          const padDir = dirText(iss.pad_dir ?? iss.direction)
          let text = ""
          switch (iss.kind) {
            case "swapped":
              text =
                iss.pad_name && iss.pad_name.toLowerCase() !== iss.name.toLowerCase()
                  ? t("params.swappedRenamed", { name: iss.name, padName: iss.pad_name, padDir, dir })
                  : t("params.swapped", { name: iss.name, padDir, dir })
              break
            case "typo":
              text = t("params.typo", { name: iss.name, padName: iss.pad_name ?? "", dir })
              break
            case "missing":
              text = t("params.missing", { name: iss.name, dir })
              break
            case "extra":
              text = t("params.extra", { name: iss.name, dir: padDir })
              break
          }
          return (
            <li key={`${iss.kind}-${iss.name}-${i}`} className="list-disc break-words">
              {text}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

function fieldRowTint(label: string): string {
  switch (label) {
    case "Name":
    case "External Name":
      return "bg-field-name"
    default:
      return ""
  }
}

function Fields({
  step,
  active,
  copied,
  flash,
  onCopy,
}: {
  step: Step
  active: number
  copied?: number[]
  flash: { index: number; seq: number } | null
  onCopy: (i: number) => void
}) {
  const t = useT()
  const nonCode = step.fields.map((f, i) => ({ f, i })).filter(({ f }) => !f.code)
  if (nonCode.length === 0) return null

  const general = nonCode.filter(({ f }) => f.label !== "Input" && f.label !== "Output")
  const inputs = nonCode.filter(({ f }) => f.label === "Input")
  const outputs = nonCode.filter(({ f }) => f.label === "Output")
  const extraInputs = (step.paramIssues ?? []).filter((iss) => iss.kind === "extra" && (iss.pad_dir ?? iss.direction) === "input")
  const extraOutputs = (step.paramIssues ?? []).filter((iss) => iss.kind === "extra" && (iss.pad_dir ?? iss.direction) === "output")

  const renderFieldRow = (f: Field, i: number, opts?: { idx?: number; total?: number; param?: boolean }) => {
    const tint = opts?.param ? "" : fieldRowTint(f.label)
    const done = (copied?.includes(i) ?? false) || f.status === "synced"
    const flashing = flash?.index === i
    const label = fieldLabel(t, f.label)
    return (
      <div
        key={i}
        className={cn(
          "relative grid items-center gap-3 py-1.5 pr-1.5 pl-3",
          opts?.param ? "grid-cols-[2.5rem_1fr_auto_auto]" : "grid-cols-[8rem_1fr_auto]",
          tint,
          i === active && ["shadow-[inset_3px_0_0_var(--ring)]", !tint && "bg-accent/60"],
        )}
      >
        {flashing && <span key={flash.seq} aria-hidden="true" className="field-copy-flash pointer-events-none absolute inset-0" />}
        {opts?.param ? (
          <span className="text-muted-foreground font-mono text-xs tabular-nums">
            {opts.idx}/{opts.total}
          </span>
        ) : (
          <dt className="text-muted-foreground truncate text-xs">{label}</dt>
        )}
        <dd
          className={cn(
            "selectable min-w-0 break-words transition-colors duration-150",
            opts?.param && "font-mono font-semibold",
            f.status === "synced" && "text-muted-foreground font-normal",
            !opts?.param && done && "text-muted-foreground",
          )}
        >
          {fieldValue(t, f.label, f.value)}
        </dd>
        {opts?.param && <ParamBadge field={f} />}
        {f.ref ? (
          <span className="h-8" />
        ) : (
          <Button
            variant="ghost"
            size="icon"
            className="group transition-transform duration-100 active:scale-95"
            title={done ? t("common.copied") : t("common.copy")}
            aria-label={`${t(done ? "common.copied" : "common.copy")} ${label}`}
            onClick={() => onCopy(i)}
          >
            {done ? (
              <>
                <Check className="text-applied field-check-pop group-hover:hidden" />
                <Copy className="hidden group-hover:block" />
              </>
            ) : (
              <Copy />
            )}
          </Button>
        )}
      </div>
    )
  }

  return (
    <div className="grid gap-3">
      {general.length > 0 && <dl className="divide-y overflow-hidden rounded-md border">{general.map(({ f, i }) => renderFieldRow(f, i))}</dl>}

      {(inputs.length > 0 || extraInputs.length > 0) && (
        <section className="border-input-border overflow-hidden rounded-md border" aria-label={t("fields.inputs", { n: inputs.length })}>
          <header className="bg-input-surface border-input-border flex items-center justify-between gap-2 border-b px-3 py-1.5">
            <h2 className="text-input-accent flex items-center gap-1.5 text-xs font-semibold tracking-wide uppercase">
              <ArrowRight className="size-3.5" />
              {t("fields.inputs", { n: inputs.length })}
            </h2>
            <span className="text-muted-foreground text-xs">{t("fields.inputsHint")}</span>
          </header>
          <div className="divide-y">
            {inputs.map(({ f, i }, idx) => renderFieldRow(f, i, { param: true, idx: idx + 1, total: inputs.length }))}
            {extraInputs.map((iss, idx) => (
              <div key={`extra-in-${idx}`} className="bg-destructive/5 flex items-center justify-between gap-3 px-3 py-1.5 text-xs">
                <span className="selectable text-destructive font-mono font-semibold break-all">{iss.name}</span>
                <span className="text-destructive shrink-0 font-medium">{t("fields.removeExtra")}</span>
              </div>
            ))}
          </div>
        </section>
      )}

      {(outputs.length > 0 || extraOutputs.length > 0) && (
        <section className="border-output-border overflow-hidden rounded-md border" aria-label={t("fields.outputs", { n: outputs.length })}>
          <header className="bg-output-surface border-output-border flex items-center justify-between gap-2 border-b px-3 py-1.5">
            <h2 className="text-output-accent flex items-center gap-1.5 text-xs font-semibold tracking-wide uppercase">
              <ArrowLeft className="size-3.5" />
              {t("fields.outputs", { n: outputs.length })}
            </h2>
            <span className="text-muted-foreground text-xs">{t("fields.outputsHint")}</span>
          </header>
          <div className="divide-y">
            {outputs.map(({ f, i }, idx) => renderFieldRow(f, i, { param: true, idx: idx + 1, total: outputs.length }))}
            {extraOutputs.map((iss, idx) => (
              <div key={`extra-out-${idx}`} className="bg-destructive/5 flex items-center justify-between gap-3 px-3 py-1.5 text-xs">
                <span className="selectable text-destructive font-mono font-semibold break-all">{iss.name}</span>
                <span className="text-destructive shrink-0 font-medium">{t("fields.removeExtra")}</span>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}

function ParamBadge({ field }: { field: Field }) {
  const t = useT()
  switch (field.status) {
    case "synced":
      return (
        <span className="bg-applied/10 text-applied inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap">
          <Check className="size-3" />
          {t("fields.inPad")}
        </span>
      )
    case "missing":
      return (
        <span className="bg-pending/15 text-pending inline-flex items-center rounded px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap">
          {t("fields.missing")}
        </span>
      )
    case "swapped":
      return (
        <span className="bg-destructive/15 text-destructive inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-semibold whitespace-nowrap">
          <AlertTriangle className="size-3" />
          {t(field.padDir === "output" ? "fields.swappedToOutput" : "fields.swappedToInput")}
        </span>
      )
    case "typo":
      return (
        <span className="bg-output-surface text-output-accent inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap">
          <AlertTriangle className="size-3" />
          {t("fields.typo", { name: field.padName ?? "" })}
        </span>
      )
    default:
      return <span />
  }
}

function Preview({ step }: { step: Step }) {
  const revision = useData((s) => s.snapshot.revision)
  const [code, setCode] = useState("")
  useEffect(() => {
    let current = true
    api.code(step.key).then(
      (c) => current && setCode(c),
      () => current && setCode(""),
    )
    return () => {
      current = false
    }
  }, [step.key, revision])
  return code ? <CodeBlock code={code} className="max-h-[60vh]" /> : null
}

export function useLearn() {
  const t = useT()
  return async (flow: string) => {
    try {
      const r = await api.learn(flow)
      toast.success(t("connections.learned", { conns: r.connections_learned, screens: r.screens_added, controls: r.controls_added }))
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }
}

function FlowToolbar({ flow }: { flow: Flow }) {
  const t = useT()
  const learn = useLearn()
  const [renaming, setRenaming] = useState(false)
  const [contextOpen, setContextOpen] = useState(false)
  const [importing, setImporting] = useState(false)
  const [name, setName] = useState("")

  const run = (work: Promise<unknown>, done?: string) =>
    void work.then(
      () => done && toast.success(done),
      (err) => toast.error(t("error.generic"), { description: errorText(err) }),
    )

  return (
    <>
      <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b px-3 py-1.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            variant="secondary"
            size="sm"
            title={t("flow.context")}
            onClick={() => setContextOpen(true)}
          >
            <Sparkles className="size-3.5!" />
            {t("flow.context.short")}
          </Button>
          <Button variant="outline" size="sm" title={t("flow.importAI")} onClick={() => setImporting(true)}>
            <ClipboardPaste className="size-3.5!" />
            {t("flow.importAI.short")}
          </Button>
        </div>

        <div className="ml-auto flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={t("flow.folder")}
            aria-label={t("flow.folder")}
            onClick={() => run(api.openFlowFolder(flow.name))}
          >
            <FolderOpen className="size-3.5!" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={t("flow.refresh")}
            aria-label={t("flow.refresh")}
            onClick={() => run(api.refresh())}
          >
            <RefreshCw className="size-3.5!" />
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon" className="size-7" aria-label={t("flow.menu")}>
                <Ellipsis className="size-3.5!" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void learn(flow.name)}>
                <GraduationCap />
                {t("flow.learn")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onSelect={() => {
                  setName(flow.name)
                  setRenaming(true)
                }}
              >
                <Pencil />
                {t("flow.rename")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      <Dialog open={renaming} onOpenChange={setRenaming}>
        <DialogContent>
          <DialogTitle>{t("flow.rename")}</DialogTitle>
          <DialogDescription>{t("flow.rename.body")}</DialogDescription>
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              api.renameFlow(flow.name, name).then(
                (folder) => {
                  setRenaming(false)
                  useUI.getState().openFlow(folder)
                },
                (err) => toast.error(t("error.generic"), { description: errorText(err) }),
              )
            }}
          >
            <Input aria-label={t("detect.name")} value={name} onChange={(e) => setName(e.target.value)} />
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="ghost">{t("common.cancel")}</Button>
              </DialogClose>
              <Button type="submit" disabled={!name.trim() || name.trim() === flow.name}>
                {t("common.save")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ContextDialog flow={flow.name} open={contextOpen} onOpenChange={setContextOpen} />
      <ImportAIDialog flow={flow.name} open={importing} onOpenChange={setImporting} />
    </>
  )
}
