import { Copy, Search } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { toast } from "sonner"

import { CodeBlock } from "@/components/code-block"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { api, errorText, type KBAction, type KBHit } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { useData } from "@/lib/stores"
import { cn } from "@/lib/utils"

export function ActionsScreen() {
  const t = useT()
  const kb = useData((s) => s.snapshot.kb)
  const [modules, setModules] = useState<string[]>([])
  const [module, setModule] = useState("")
  const [query, setQuery] = useState("")
  const [hits, setHits] = useState<KBHit[] | null>(null)
  const [action, setAction] = useState<KBAction | null>(null)
  const [updating, setUpdating] = useState(false)

  const fail = (err: unknown) => void toast.error(t("error.generic"), { description: errorText(err) })

  useEffect(() => {
    api.kbModules().then((m) => setModules(m.map((x) => x.name)), fail)
  }, [kb.version])

  useEffect(() => {
    let current = true
    const timer = setTimeout(() => {
      api.kbSearch(query, module).then((r) => current && setHits(r.results ?? []), fail)
    }, 120)
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [query, module, kb.version])

  const show = (id: string) => void api.kbShow(id).then(setAction, fail)
  const update = async () => {
    setUpdating(true)
    try {
      const r = await api.kbUpdate()
      toast.success(r.updated ? t("actions.updated", { version: r.new_version }) : t("actions.latest"))
    } catch (err) {
      fail(err)
    } finally {
      setUpdating(false)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
      <section className="flex max-h-[45%] min-h-0 shrink-0 flex-col border-b lg:max-h-none lg:w-80 lg:border-r lg:border-b-0">
        <div className="grid gap-2 p-3">
          <div className="relative">
            <Search className="text-muted-foreground absolute top-2.5 left-2.5 size-4" />
            <Input autoFocus className="pl-8" aria-label={t("common.search")} placeholder={t("actions.placeholder")} value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
          <select
            aria-label={t("actions.all")}
            className="border-input bg-background h-8 rounded-md border px-2 text-sm"
            value={module}
            onChange={(e) => setModule(e.target.value)}
          >
            <option value="">{t("actions.all")}</option>
            {modules.map((m) => (
              <option key={m}>{m}</option>
            ))}
          </select>
        </div>
        <ul className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
          {hits?.length === 0 && <li className="text-muted-foreground px-2 py-2">{t("actions.empty")}</li>}
          {hits?.map((h) => (
            <li key={h.action_id}>
              <button
                type="button"
                aria-current={action?.actionId === h.action_id || undefined}
                onClick={() => show(h.action_id)}
                className={cn("w-full rounded-md px-2 py-1.5 text-left font-mono text-xs break-all", action?.actionId === h.action_id ? "bg-accent" : "hover:bg-accent/60")}
              >
                {h.action_id}
              </button>
            </li>
          ))}
        </ul>
        <footer className="text-muted-foreground flex items-center justify-between gap-2 border-t py-1.5 pr-1.5 pl-4 text-xs">
          {t("actions.version", { n: kb.action_count, version: kb.version })}
          <Button variant="ghost" size="sm" disabled={updating} onClick={() => void update()}>
            {t("actions.update")}
          </Button>
        </footer>
      </section>
      <section className="min-h-0 min-w-0 flex-1 overflow-y-auto">
        {action ? <ActionDetail action={action} onOpen={show} /> : <p className="text-muted-foreground p-5">{t("actions.pick")}</p>}
      </section>
    </div>
  )
}

function ActionDetail({ action, onOpen }: { action: KBAction; onOpen: (id: string) => void }) {
  const t = useT()
  const copy = (text: string) =>
    void api.copyText(text).then(
      () => toast.success(t("common.copied")),
      (err) => toast.error(t("error.copy"), { description: errorText(err) }),
    )
  return (
    <div className="grid w-full grid-cols-1 gap-5 p-6">
      <h1 className="selectable text-base font-semibold break-all">{action.actionId}</h1>
      {(["template", "example"] as const).map((part) => {
        const code = part === "template" ? action.template : action.golden_example
        return (
          <Section
            key={part}
            title={t(`actions.${part}`)}
            aside={
              <Button variant="ghost" size="icon" aria-label={`${t("common.copy")} ${t(`actions.${part}`)}`} onClick={() => copy(code)}>
                <Copy />
              </Button>
            }
          >
            <CodeBlock code={code} className="whitespace-pre-wrap" />
          </Section>
        )
      })}
      {!!action.input_params?.length && (
        <Section title={t("actions.inputs")}>
          <ul className="divide-y rounded-md border">
            {action.input_params.map((p) => (
              <li key={p.name} className="selectable px-3 py-2">
                <span className="font-medium">{p.name}</span> <span className="text-muted-foreground text-xs">{[p.type, p.required && t("actions.required")].filter(Boolean).join(" · ")}</span>
                {!!p.enumValues?.length && <p className="text-muted-foreground mt-0.5 font-mono text-xs break-all">{p.enumValues.join(", ")}</p>}
              </li>
            ))}
          </ul>
        </Section>
      )}
      {!!action.output_params?.length && (
        <Section title={t("actions.outputs")}>
          <ul className="divide-y rounded-md border">
            {action.output_params.map((p) => (
              <li key={p.name} className="selectable px-3 py-2">
                <span className="font-medium">{p.name}</span> <span className="text-muted-foreground text-xs">{p.type}</span>
              </li>
            ))}
          </ul>
        </Section>
      )}
      {!!action.sibling_selectors?.length && (
        <Section title={t("actions.siblings")}>
          <ul className="grid justify-items-start gap-1">
            {action.sibling_selectors.map((id) => (
              <li key={id}>
                <button type="button" className="text-left font-mono text-xs break-all underline underline-offset-4" onClick={() => onOpen(id)}>
                  {id}
                </button>
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  )
}

function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section className="min-w-0">
      <div className="mb-1.5 flex min-h-8 items-center justify-between">
        <h2 className="font-medium">{title}</h2>
        {aside}
      </div>
      {children}
    </section>
  )
}
