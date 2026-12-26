import { CircleX, ClipboardCopy, ClipboardPaste, TriangleAlert } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"

import { ImportAIDialog } from "@/components/import-ai-dialog"
import { Button } from "@/components/ui/button"
import { api, errorText, type Diagnostic } from "@/lib/api"
import { problemsText, useT } from "@/lib/i18n"
import { currentFlow, useData, useUI } from "@/lib/stores"

export function CheckScreen() {
  const t = useT()
  const [importing, setImporting] = useState(false)
  const flow = currentFlow(
    useData((s) => s.snapshot.flows),
    useUI((s) => s.flow),
  )
  if (!flow) return <p className="text-muted-foreground p-6">{t("detect.missing")}</p>

  const groups = new Map<string, Diagnostic[]>()
  for (const d of flow.diagnostics) {
    const unit = !d.unit || d.unit === "(flow)" ? t("check.wholeFlow") : d.unit
    groups.set(unit, [...(groups.get(unit) ?? []), d])
  }

  const copyForAI = () => {
    const lines = flow.diagnostics.map((d) => {
      const where = [d.file || d.unit, d.line].filter(Boolean).join(":")
      return `- [${d.severity}] ${where} (${d.layer}/${d.rule}) ${d.message}${d.suggestion ? ` -> ${d.suggestion}` : ""}`
    })
    api
      .copyText(
        `padc check ${flow.name}\n${lines.join("\n")}\n\nReturn each fixed file in full inside a fenced code block with file="<path>" (for example: \`\`\`robin file="subflows/Name.robin").`,
      )
      .then(
      () => toast.success(t("check.copied")),
      (err) => toast.error(t("error.copy"), { description: errorText(err) }),
    )
  }

  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="grid w-full grid-cols-1 gap-6 p-6">
        <header className="flex flex-wrap items-center gap-3">
          <h1 className="flex-1 text-lg font-semibold">
            {flow.diagnostics.length === 0
              ? t("check.clean")
              : problemsText(t, flow.errors, flow.warnings)}
          </h1>
          {flow.diagnostics.length > 0 && (
            <div className="flex flex-wrap gap-2">
              <Button variant="secondary" size="sm" onClick={copyForAI}>
                <ClipboardCopy className="size-3.5!" />
                {t("check.copy")}
              </Button>
              <Button variant="outline" size="sm" onClick={() => setImporting(true)}>
                <ClipboardPaste className="size-3.5!" />
                {t("check.importAI")}
              </Button>
            </div>
          )}
        </header>
        {[...groups].map(([unit, list]) => (
          <section key={unit} className="min-w-0">
            <h2 className="mb-2 font-medium">{unit}</h2>
            <ul className="divide-y rounded-md border">
              {list.map((d, i) => (
                <li key={i} className="selectable flex gap-3 px-3 py-2.5">
                  {d.severity === "error" ? (
                    <CircleX className="text-destructive mt-0.5 size-4 shrink-0" />
                  ) : (
                    <TriangleAlert className="text-pending mt-0.5 size-4 shrink-0" />
                  )}
                  <div className="min-w-0 flex-1">
                    <p className="break-words">{d.message}</p>
                    {d.suggestion && <p className="text-muted-foreground mt-0.5 break-words">{d.suggestion}</p>}
                    {d.snippet && <code className="bg-muted mt-1.5 block max-w-full rounded px-2.5 py-1.5 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words [overflow-wrap:anywhere]">{d.snippet}</code>}
                    <p className="text-muted-foreground mt-1 text-xs">
                      {[d.line ? t("check.line", { n: d.line }) : "", d.rule].filter(Boolean).join(" · ")}
                    </p>
                  </div>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
      <ImportAIDialog flow={flow.name} open={importing} onOpenChange={setImporting} />
    </div>
  )
}
