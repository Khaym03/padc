import { Check, ClipboardPaste, Copy, Ellipsis, FolderOpen, GraduationCap, Pencil, RefreshCw, Sparkles } from "lucide-react"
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
import { api, errorText, type Flow, type Step } from "@/lib/api"
import { fieldLabel, fieldValue, problemsText, useT, type T } from "@/lib/i18n"
import { currentFlow, currentStep, nextStep, stepStatus, useData, useUI } from "@/lib/stores"
import { cn } from "@/lib/utils"

export function FlowScreen() {
  const t = useT()
  const flows = useData((s) => s.snapshot.flows)
  const { flow: name, stepKey, adding } = useUI()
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
      <FlowToolbar flow={flow} />
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <StepList flow={flow} selected={step} />
        {step && <StepDetail key={step.key} flow={flow} step={step} />}
      </div>
    </div>
  )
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
  // Its parameters or scope changed too: those come before the code.
  if (s.fields[s.start]?.code !== true && s.scope) {
    return [t("guide.scope", { scope: t(`scope.${s.scope}`) }), t("guide.paste", { name: s.name })]
  }
  return [t("guide.paste", { name: s.name })]
}

function StepDetail({ flow, step }: { flow: Flow; step: Step }) {
  const t = useT()
  const { stepKey, field: chosen } = useUI()
  const copied = useUI((s) => s.copiedFields[step.key])
  const copyingRef = useRef(false)
  const [confirming, setConfirming] = useState(false)
  const [flash, setFlash] = useState<{ index: number; seq: number } | null>(null)
  const status = stepStatus(step)
  const index = stepKey === step.key && step.fields[chosen] ? chosen : step.start
  const field = step.fields[index]
  const instructions = guide(t, step)

  const copy = async (i: number, bootstrap = false) => {
    if (copyingRef.current) return
    copyingRef.current = true
    try {
      const res = await api.copyField(step.key, i, bootstrap)
      if (res.stubbed > 0) toast.warning(t("step.stubbed", { n: res.stubbed }))
      else if (res.issues) toast.warning(t("step.issues", { issues: res.issues }))
      const ui = useUI.getState()
      ui.markFieldCopied(step.key, i)
      setFlash((prev) => ({ index: i, seq: (prev?.seq ?? 0) + 1 }))
      if (res.next >= 0) {
        useUI.setState({ stepKey: step.key, field: res.next })
        return
      }
      // The snapshot that marks this step as copied arrives on its own; look past it meanwhile.
      const next = nextStep(flow, step.key)
      if (next) ui.selectStep(next)
      else {
        useUI.setState({ stepKey: step.key, field: step.start })
        toast.success(t("step.allCopied"))
      }
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    } finally {
      copyingRef.current = false
    }
  }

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
      <div className="grid w-full grid-cols-1 gap-5 p-6">
        <header className="grid gap-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="selectable min-w-0 text-lg font-semibold break-words">{step.name}</h1>
            <StatusLabel status={status} />
          </div>
          <p className="text-muted-foreground text-xs">
            {t(step.kind === "variable" ? (step.direction === "output" ? "kind.output" : "kind.input") : `kind.${step.kind}`)}
            {step.scope && ` · ${t(`scope.${step.scope}`)}`}
          </p>
          {step.description && step.kind !== "variable" && <p className="selectable mt-1">{step.description}</p>}
        </header>

        {instructions.length > 1 ? (
          <ol className="grid list-decimal gap-1 pl-5">
            {instructions.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ol>
        ) : (
          <p>{instructions[0]}</p>
        )}

        <div className="flex flex-wrap items-center gap-2">
          {status === "conflict" ? (
            <>
              <Button onClick={() => void copy(step.start)}>
                <Copy />
                {t("step.keepLocal")}
              </Button>
              {step.hasCode && (
                <Button variant="outline" onClick={() => setConfirming(true)}>
                  {t("step.usePad")}
                </Button>
              )}
            </>
          ) : status === "pending" && field ? (
            <Button size="lg" onClick={() => void copy(index)}>
              <Copy />
              {t("step.copyNext", { field: fieldLabel(t, field.label).toLowerCase() })}
            </Button>
          ) : (
            step.hasCode && (
              <Button variant="outline" onClick={() => void copy(step.fields.length - 1)}>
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

        <Fields step={step} active={status === "pending" ? index : -1} copied={copied} flash={flash} onCopy={(i) => void copy(i)} />
        {step.hasCode && <Preview step={step} />}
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

function fieldRowTint(label: string): string {
  switch (label) {
    case "Name":
    case "External Name":
      return "bg-field-name"
    case "Input":
      return "bg-field-input"
    case "Output":
      return "bg-field-output"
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
  const rows = step.fields.map((f, i) => ({ f, i })).filter(({ f }) => !f.code)
  if (rows.length === 0) return null
  return (
    <dl className="divide-y overflow-hidden rounded-md border">
      {rows.map(({ f, i }) => {
        const tint = fieldRowTint(f.label)
        const done = copied?.includes(i) ?? false
        const flashing = flash?.index === i
        const label = fieldLabel(t, f.label)
        return (
          <div
            key={i}
            className={cn(
              "relative grid grid-cols-[8rem_1fr_auto] items-center gap-3 py-1.5 pr-1.5 pl-3",
              tint,
              i === active && ["shadow-[inset_2px_0_0_var(--ring)]", !tint && "bg-accent/60"],
            )}
          >
            {flashing && <span key={flash.seq} aria-hidden="true" className="field-copy-flash pointer-events-none absolute inset-0" />}
            <dt className="text-muted-foreground truncate text-xs">{label}</dt>
            <dd className={cn("selectable min-w-0 break-words transition-colors duration-150", done && "text-muted-foreground")}>
              {fieldValue(t, f.label, f.value)}
            </dd>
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
      })}
    </dl>
  )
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
