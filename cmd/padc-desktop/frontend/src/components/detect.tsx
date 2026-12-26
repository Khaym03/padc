import { Check, LoaderCircle } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { api, errorText, type DetectedFlow } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { useData } from "@/lib/stores"

/** Explains how to make PAD's flows visible and lists the ones found, live. */
export function DetectFlows({ onAdded }: { onAdded: (folder: string) => void }) {
  const t = useT()
  const detected = useData((s) => s.snapshot.detected)
  const language = useData((s) => s.preferences.language)
  const [naming, setNaming] = useState<DetectedFlow | null>(null)
  const [name, setName] = useState("")
  const [busy, setBusy] = useState("")

  const add = async (flow: DetectedFlow, as: string) => {
    setBusy(flow.id)
    try {
      onAdded(await api.addFlow(flow.id, as))
      setNaming(null)
    } catch (err) {
      toast.error(t("error.generic"), { description: errorText(err) })
    } finally {
      setBusy("")
    }
  }

  const when = (iso: string) =>
    new Date(iso).toLocaleString(language, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })

  return (
    <div className="grid gap-5">
      <div className="grid gap-2">
        <p>{t("detect.how")}</p>
        <ol className="text-muted-foreground grid list-decimal gap-1 pl-5">
          <li>{t("detect.1")}</li>
          <li>{t("detect.2")}</li>
          <li>{t("detect.3")}</li>
        </ol>
      </div>

      <div aria-live="polite">
        {detected.length === 0 ? (
          <p className="text-muted-foreground flex items-center gap-2 rounded-md border border-dashed px-3 py-4">
            <LoaderCircle className="size-4 shrink-0 animate-spin" />
            {t("detect.waiting")}
          </p>
        ) : (
          <>
            <h3 className="mb-2 font-medium">{t("detect.found")}</h3>
            <ul className="divide-y rounded-md border">
              {detected.map((f) => (
                <li key={f.id} className="flex items-center gap-3 py-2 pr-2 pl-3">
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium">{f.named ? f.name : t("detect.unnamed")}</p>
                    <p className="text-muted-foreground truncate text-xs">
                      {when(f.modTime)} · {f.named ? t("detect.subflows", { n: f.subflows }) : f.id}
                    </p>
                  </div>
                  {f.added ? (
                    <span className="text-applied flex items-center gap-1.5 px-3 text-xs">
                      <Check className="size-3.5" />
                      {t("detect.added")}
                    </span>
                  ) : (
                    <Button
                      variant="secondary"
                      size="sm"
                      disabled={busy !== ""}
                      aria-label={`${t("detect.add")} ${f.named ? f.name : f.id}`}
                      onClick={() => {
                        if (f.named) return void add(f, "")
                        setName("")
                        setNaming(f)
                      }}
                    >
                      {t("detect.add")}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
            <p className="text-muted-foreground mt-2 text-xs">{t("detect.missing")}</p>
          </>
        )}
      </div>

      <Dialog open={naming !== null} onOpenChange={(open) => !open && setNaming(null)}>
        <DialogContent>
          <DialogTitle>{t("detect.unnamed")}</DialogTitle>
          <DialogDescription>{t("detect.unnamed.body")}</DialogDescription>
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              if (naming && name.trim()) void add(naming, name)
            }}
          >
            <Input aria-label={t("detect.name")} placeholder={t("detect.name")} value={name} onChange={(e) => setName(e.target.value)} />
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="ghost">{t("common.cancel")}</Button>
              </DialogClose>
              <Button type="submit" disabled={!name.trim() || busy !== ""}>
                {t("detect.add")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
