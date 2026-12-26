import { ClipboardPaste } from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { api, errorText, type AIFilePreview } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { cn } from "@/lib/utils"

interface ImportAIDialogProps {
  flow: string
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function ImportAIDialog({ flow, open, onOpenChange }: ImportAIDialogProps) {
  const t = useT()
  const [text, setText] = useState("")
  const [files, setFiles] = useState<AIFilePreview[]>([])
  const [error, setError] = useState("")
  const [applying, setApplying] = useState(false)

  useEffect(() => {
    if (!open) return
    setError("")
    api.clipboardText().then(
      (clip) => {
        if (clip) setText(clip)
      },
      () => undefined,
    )
  }, [open])

  useEffect(() => {
    if (!open) return
    if (!text.trim()) {
      setFiles([])
      setError("")
      return
    }
    let current = true
    const timer = setTimeout(() => {
      api.previewAIResponse(flow, text).then(
        (prev) => {
          if (!current) return
          setFiles(prev.files ?? [])
          setError("")
        },
        (err) => {
          if (!current) return
          setFiles([])
          setError(errorText(err))
        },
      )
    }, 150)
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [flow, open, text])

  const changesCount = files.filter((f) => f.action !== "unchanged").length

  const paste = () => {
    api.clipboardText().then(
      (clip) => setText(clip),
      (err) => toast.error(t("error.generic"), { description: errorText(err) }),
    )
  }

  const apply = async () => {
    setApplying(true)
    try {
      const res = await api.applyAIResponse(flow, text)
      toast.success(t("ai.applied", { created: res.created, updated: res.updated }))
      setText("")
      onOpenChange(false)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setApplying(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <div className="grid gap-1">
          <DialogTitle>{t("ai.title")}</DialogTitle>
          <DialogDescription>{t("ai.body")}</DialogDescription>
        </div>

        <div className="grid gap-2">
          <div className="flex justify-end">
            <Button variant="secondary" size="sm" onClick={paste}>
              <ClipboardPaste className="size-3.5!" />
              {t("ai.paste")}
            </Button>
          </div>
          <textarea
            aria-label={t("ai.title")}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t("ai.placeholder")}
            rows={10}
            className="selectable border-input bg-background placeholder:text-muted-foreground focus-visible:outline-ring min-h-48 w-full resize-y rounded-md border p-3 font-mono text-xs leading-relaxed"
          />
        </div>

        {error && (
          <p role="alert" className="selectable text-destructive text-xs break-words">
            {error}
          </p>
        )}

        {!error && files.length === 0 && <p className="text-muted-foreground text-xs">{t("ai.empty")}</p>}

        {!error && files.length > 0 && (
          <ul className="divide-y rounded-md border">
            {files.map((f) => (
              <li key={f.path} className="flex items-center gap-3 px-3 py-2 text-xs">
                <span className="selectable min-w-0 flex-1 truncate font-mono">{f.path}</span>
                <span className="text-muted-foreground tabular-nums">{t("ai.lines", { n: f.lines })}</span>
                <span
                  className={cn(
                    "rounded-full px-2 py-0.5 text-[11px] font-medium",
                    f.action === "create" && "bg-applied/15 text-applied",
                    f.action === "update" && "bg-pending/15 text-pending",
                    f.action === "unchanged" && "bg-muted text-muted-foreground",
                  )}
                >
                  {t(`ai.${f.action}`)}
                </span>
              </li>
            ))}
          </ul>
        )}

        <DialogFooter>
          <DialogClose asChild>
            <Button variant="ghost">{t("common.cancel")}</Button>
          </DialogClose>
          <Button disabled={applying || !!error || changesCount === 0} onClick={() => void apply()}>
            {t("ai.apply")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
