import {
  AlertTriangle,
  CheckCircle2,
  CircleX,
  ClipboardCopy,
  ClipboardPaste,
  Clock,
  FolderOpen,
  Loader2,
  Play,
  ShieldCheck,
  Sparkles,
} from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"

import { ImportAIDialog } from "@/components/import-ai-dialog"
import { ValidateTestDialog } from "@/components/validate-test-dialog"
import { Button } from "@/components/ui/button"
import { api, errorText, type TestCaseInfo, type TestStatus } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { currentFlow, useData, useTestRun, useUI } from "@/lib/stores"
import { cn } from "@/lib/utils"

function statusBadge(status: TestStatus) {
  switch (status) {
    case "passed":
      return { Icon: CheckCircle2, cls: "bg-applied/15 text-applied" }
    case "passed_inferred":
      return { Icon: CheckCircle2, cls: "bg-input-surface text-input-accent" }
    case "failed":
    case "error":
    case "timeout":
      return { Icon: CircleX, cls: "bg-destructive/15 text-destructive" }
    default:
      return { Icon: Clock, cls: "bg-muted text-muted-foreground" }
  }
}

export function TestsScreen() {
  const t = useT()
  const flow = currentFlow(
    useData((s) => s.snapshot.flows),
    useUI((s) => s.flow),
  )
  const testRun = useTestRun()
  const [importing, setImporting] = useState(false)
  const [validating, setValidating] = useState(false)

  const subflows = (flow?.steps ?? []).filter((s) => s.kind === "subflow").map((s) => s.name)
  const [selectedSubflow, setSelectedSubflow] = useState("")

  useEffect(() => {
    if (!subflows.includes(selectedSubflow)) {
      setSelectedSubflow(subflows[0] ?? "")
    }
  }, [flow?.name, subflows.join("|"), selectedSubflow])

  if (!flow) return <p className="text-muted-foreground p-6">{t("detect.missing")}</p>

  const tests = flow.tests ?? []
  const passedCount = tests.filter((tc) => tc.status === "passed" || tc.status === "passed_inferred").length
  const failedCount = tests.filter((tc) => tc.status === "failed" || tc.status === "error" || tc.status === "timeout").length
  const runningThisFlow = testRun.running && testRun.flow === flow.name

  const summary =
    tests.length === 0
      ? t("tests.title")
      : failedCount > 0
        ? t("tests.summary.failed", { failed: failedCount, total: tests.length })
        : passedCount === tests.length
          ? t("tests.summary.passed", { passed: passedCount, total: tests.length })
          : t("tests.summary.total", { total: tests.length })

  const runTests = async (testId: string) => {
    try {
      const rep = await api.runFlowTests(flow.name, testId)
      toast[rep.passed ? "success" : "error"](
        t("tests.runDone", { passed: rep.passed_count, failed: rep.failed_count + rep.timeout_count }),
      )
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }

  const copyFailure = async (testId: string) => {
    try {
      await api.copyTestFailurePrompt(flow.name, testId)
      toast.success(t("tests.copyFailure.done"))
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    }
  }

  const copyWritePrompt = async (subflow: string) => {
    try {
      await api.copyWriteTestPrompt(flow.name, subflow)
      toast.success(t("tests.create.askAI.done"))
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    }
  }

  const copyScaffold = async (subflow: string) => {
    try {
      await api.scaffoldFlowTest(flow.name, subflow)
      toast.success(t("tests.scaffold.done"))
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    }
  }

  const openGif = async (gifPath: string) => {
    try {
      await api.openTestGifFolder(gifPath)
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }

  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="grid w-full grid-cols-1 gap-5 p-6">
        <header className="flex flex-wrap items-center gap-2.5">
          <h1 className="mr-auto text-lg font-semibold">{summary}</h1>
          {tests.length > 0 && (
            <Button size="sm" disabled={runningThisFlow} onClick={() => void runTests("")}>
              {runningThisFlow && !testRun.testId ? <Loader2 className="size-3.5! animate-spin" /> : <Play className="size-3.5!" />}
              {runningThisFlow && !testRun.testId ? t("tests.running") : t("tests.runAll")}
            </Button>
          )}
          <Button variant="secondary" size="sm" onClick={() => setValidating(true)}>
            <ShieldCheck className="size-3.5!" />
            {t("tests.validate")}
          </Button>
          <Button variant="outline" size="sm" onClick={() => setImporting(true)}>
            <ClipboardPaste className="size-3.5!" />
            {t("tests.importAI")}
          </Button>
        </header>

        <section className="bg-muted/40 grid gap-3 rounded-lg border p-4">
          <p className="text-sm font-medium">{t("tests.create.title")}</p>
          {subflows.length === 0 ? (
            <p className="text-muted-foreground text-xs">{t("tests.create.noSubflows")}</p>
          ) : (
            <div className="flex flex-wrap items-center gap-2">
              <select
                aria-label={t("tests.create.pick")}
                value={selectedSubflow}
                onChange={(e) => setSelectedSubflow(e.target.value)}
                className="border-input bg-background focus-visible:outline-ring h-8 min-w-52 flex-1 rounded-md border px-2.5 font-mono text-xs"
              >
                {subflows.map((sf) => (
                  <option key={sf} value={sf}>
                    {sf}
                  </option>
                ))}
              </select>
              <Button variant="secondary" size="sm" disabled={!selectedSubflow} onClick={() => void copyWritePrompt(selectedSubflow)}>
                <Sparkles className="size-3.5!" />
                {t("tests.create.askAI")}
              </Button>
              <Button variant="outline" size="sm" disabled={!selectedSubflow} onClick={() => void copyScaffold(selectedSubflow)}>
                <ClipboardCopy className="size-3.5!" />
                {t("tests.create.scaffold")}
              </Button>
            </div>
          )}
        </section>

        {tests.length === 0 ? (
          <div className="text-muted-foreground grid gap-1 rounded-lg border border-dashed p-8 text-center text-sm">
            <p className="text-foreground font-medium">{t("tests.empty")}</p>
            <p className="text-xs">{t("tests.empty.hint")}</p>
          </div>
        ) : (
          <ul className="grid gap-3">
            {tests.map((tc) => (
              <TestCard
                key={tc.test_id}
                tc={tc}
                running={runningThisFlow && (!testRun.testId || testRun.testId === tc.test_id)}
                onRun={() => void runTests(tc.test_id)}
                onCopyFailure={() => void copyFailure(tc.test_id)}
                onOpenGif={(path) => void openGif(path)}
                onUpgrade={(sf) => void copyScaffold(sf)}
              />
            ))}
          </ul>
        )}
      </div>

      <ValidateTestDialog open={validating} onOpenChange={setValidating} />
      <ImportAIDialog flow={flow.name} open={importing} onOpenChange={setImporting} />
    </div>
  )
}

function TestCard({
  tc,
  running,
  onRun,
  onCopyFailure,
  onOpenGif,
  onUpgrade,
}: {
  tc: TestCaseInfo
  running: boolean
  onRun: () => void
  onCopyFailure: () => void
  onOpenGif: (path: string) => void
  onUpgrade: (subflow: string) => void
}) {
  const t = useT()
  const { Icon, cls } = statusBadge(tc.status)
  const isFailed = tc.status === "failed" || tc.status === "error" || tc.status === "timeout"
  const gifPath = tc.latest_run?.error_gif_path
  const firstSub = tc.target_subflows?.[0]
  const statusKey = `tests.status.${tc.status}` as const

  return (
    <li className="grid gap-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="selectable font-medium">{tc.test_name}</span>
        <span className={cn("inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium", cls)}>
          <Icon className="size-3" />
          {t(statusKey)}
        </span>
        <span
          className={cn(
            "rounded-full px-2 py-0.5 text-[11px]",
            tc.has_reporter ? "bg-input-surface text-input-accent" : "bg-muted text-muted-foreground",
          )}
        >
          {t(tc.has_reporter ? "tests.reporter.json" : "tests.reporter.heuristic")}
        </span>
        <div className="ml-auto flex flex-wrap items-center gap-1.5">
          <Button size="sm" variant={isFailed ? "secondary" : "default"} disabled={running} onClick={onRun}>
            {running ? <Loader2 className="size-3.5! animate-spin" /> : <Play className="size-3.5!" />}
            {running ? t("tests.running") : t("tests.run")}
          </Button>
          <Button size="sm" variant={isFailed ? "default" : "outline"} onClick={onCopyFailure}>
            <Sparkles className="size-3.5!" />
            {t("tests.copyFailure")}
          </Button>
        </div>
      </div>

      {tc.target_subflows && tc.target_subflows.length > 0 && (
        <p className="text-muted-foreground font-mono text-xs">{tc.target_subflows.join(", ")}</p>
      )}

      {tc.missing_subflows && tc.missing_subflows.length > 0 && (
        <p role="alert" className="text-destructive flex items-center gap-1.5 text-xs font-medium">
          <AlertTriangle className="size-3.5 shrink-0" />
          {t("tests.missingSubflows", { names: tc.missing_subflows.join(", ") })}
        </p>
      )}

      {tc.latest_result && (tc.latest_result.failed_case || tc.latest_result.error_message) && (
        <div role="alert" className="border-destructive/30 bg-destructive/10 text-destructive selectable rounded-md border px-3 py-2 font-mono text-xs break-words">
          {tc.latest_result.failed_case ? `[${tc.latest_result.failed_case}] ` : ""}
          {tc.latest_result.error_message}
        </div>
      )}

      {(gifPath || (!tc.has_reporter && firstSub)) && (
        <div className="flex flex-wrap items-center gap-2">
          {gifPath && (
            <Button variant="ghost" size="sm" onClick={() => onOpenGif(gifPath)}>
              <FolderOpen className="size-3.5!" />
              {t("tests.openGif")}
            </Button>
          )}
          {!tc.has_reporter && firstSub && (
            <Button variant="ghost" size="sm" onClick={() => onUpgrade(firstSub)}>
              <ClipboardCopy className="size-3.5!" />
              {t("tests.upgrade")}
            </Button>
          )}
        </div>
      )}
    </li>
  )
}
