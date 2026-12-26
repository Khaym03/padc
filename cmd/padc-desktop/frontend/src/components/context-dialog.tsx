import { Check, Copy, FileDown, Search } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { api, errorText } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { cn } from "@/lib/utils"

interface ModuleEntry {
  name: string
  action_count: number
}

interface ContextDialogProps {
  flow: string
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function ContextDialog({ flow, open, onOpenChange }: ContextDialogProps) {
  const t = useT()
  const [modules, setModules] = useState<ModuleEntry[]>([])
  const [detected, setDetected] = useState<Set<string>>(new Set())
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [query, setQuery] = useState("")
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!open) return
    let current = true
    setQuery("")
    Promise.all([api.kbModules(), api.flowModules(flow)]).then(
      ([all, auto]) => {
        if (!current) return
        const autoSet = new Set(auto ?? [])
        setModules(all ?? [])
        setDetected(autoSet)
        setSelected(new Set(autoSet))
      },
      (err) => {
        if (current) toast.error(t("error.generic"), { description: errorText(err) })
      },
    )
    return () => {
      current = false
    }
  }, [flow, open])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return modules
      .filter((m) => !q || m.name.toLowerCase().includes(q))
      .sort((a, b) => {
        const da = detected.has(a.name) ? 0 : 1
        const db = detected.has(b.name) ? 0 : 1
        if (da !== db) return da - db
        return a.name.toLowerCase().localeCompare(b.name.toLowerCase())
      })
  }, [modules, query, detected])

  const selectedList = useMemo(() => [...selected].sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase())), [selected])
  const selectedActions = useMemo(
    () => modules.reduce((sum, m) => (selected.has(m.name) ? sum + m.action_count : sum), 0),
    [modules, selected],
  )

  const toggle = (name: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(name)) next.delete(name)
      else next.add(name)
      return next
    })
  }

  const copy = async () => {
    setBusy(true)
    try {
      await api.copyContext(flow, selectedList)
      toast.success(t("flow.context.done"))
      onOpenChange(false)
    } catch (err) {
      toast.error(t("error.copy"), { description: errorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const save = async () => {
    setBusy(true)
    try {
      const saved = await api.saveContext(flow, t("flow.context.save"), selectedList)
      if (saved) {
        toast.success(t("flow.context.saved"))
        onOpenChange(false)
      }
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <div className="grid gap-1">
          <DialogTitle>{t("context.title")}</DialogTitle>
          <DialogDescription>{t("context.body")}</DialogDescription>
        </div>

        <div className="relative">
          <Search className="text-muted-foreground absolute top-2.5 left-2.5 size-4" />
          <Input
            className="pl-8"
            aria-label={t("common.search")}
            placeholder={t("context.search")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>

        <div className="max-h-72 overflow-y-auto rounded-md border p-2">
          {filtered.length === 0 ? (
            <p className="text-muted-foreground px-2 py-4 text-center text-xs">{t("context.empty")}</p>
          ) : (
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              {filtered.map((m) => {
                const isSelected = selected.has(m.name)
                const isDetected = detected.has(m.name)
                return (
                  <button
                    key={m.name}
                    type="button"
                    aria-pressed={isSelected}
                    onClick={() => toggle(m.name)}
                    className={cn(
                      "flex items-center gap-2 rounded-md border px-2.5 py-2 text-left text-xs transition-colors",
                      isSelected ? "border-foreground bg-accent/70" : "border-border hover:bg-accent/50",
                    )}
                  >
                    <span
                      className={cn(
                        "flex size-4 shrink-0 items-center justify-center rounded border",
                        isSelected ? "border-foreground bg-foreground text-background" : "border-input",
                      )}
                    >
                      {isSelected && <Check className="size-3" />}
                    </span>
                    <span className="min-w-0 flex-1 truncate font-medium">{m.name}</span>
                    {isDetected && <span className="text-applied shrink-0 text-[10px] font-medium">{t("context.detected")}</span>}
                    <span className="text-muted-foreground shrink-0 tabular-nums">{m.action_count}</span>
                  </button>
                )
              })}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <p className="text-muted-foreground">
            {selected.size > 0
              ? t("context.selected", { mods: selected.size, actions: selectedActions })
              : t("context.noneSelected")}
          </p>
          {selected.size > 0 && (
            <Button variant="ghost" size="sm" onClick={() => setSelected(new Set())}>
              {t("context.clear")}
            </Button>
          )}
        </div>

        <DialogFooter>
          <DialogClose asChild>
            <Button variant="ghost">{t("common.cancel")}</Button>
          </DialogClose>
          <Button variant="outline" disabled={busy} onClick={() => void save()}>
            <FileDown className="size-3.5!" />
            {t("flow.context.save.short")}
          </Button>
          <Button disabled={busy} onClick={() => void copy()}>
            <Copy className="size-3.5!" />
            {t("flow.context")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
