import { CheckCircle2, CircleX, ClipboardPaste, Copy } from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { api, errorText, type TestValidationResult } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { cn } from "@/lib/utils"

interface ValidateTestDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function ValidateTestDialog({ open, onOpenChange }: ValidateTestDialogProps) {
  const t = useT()
  const [text, setText] = useState("")
  const [result, setResult] = useState<TestValidationResult | null>(null)
  const [error, setError] = useState("")
  const [copying, setCopying] = useState(false)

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
      setResult(null)
      setError("")
      return
    }
    let current = true
    const timer = setTimeout(() => {
      api.validateTestClipboard(text, false).then(
        (res) => {
          if (!current) return
          setResult(res)
          setError("")
        },
        (err) => {
          if (!current) return
          setResult(null)
          setError(errorText(err))
        },
      )
    }, 150)
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [open, text])

  const paste = () => {
    api.clipboardText().then(
      (clip) => setText(clip),
      (err) => toast.error(t("error.generic"), { description: errorText(err) }),
    )
  }

  const copyClean = async () => {
    setCopying(true)
    try {
      const res = await api.validateTestClipboard(text, true)
      setResult(res)
      if (res.copied) {
        toast.success(t("tests.validate.copied"))
        onOpenChange(false)
      }
    } catch (err) {
      setError(errorText(err))
    } finally {
      setCopying(false)
    }
  }

  const diagnostics = result?.diagnostics ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <div className="grid gap-1">
          <DialogTitle>{t("tests.validate.title")}</DialogTitle>
          <DialogDescription>{t("tests.validate.body")}</DialogDescription>
        </div>

        <div className="grid gap-2">
          <div className="flex justify-end">
            <Button variant="secondary" size="sm" onClick={paste}>
              <ClipboardPaste className="size-3.5!" />
              {t("tests.validate.paste")}
            </Button>
          </div>
          <textarea
            aria-label={t("tests.validate.title")}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t("tests.validate.placeholder")}
            rows={10}
            className="selectable border-input bg-background placeholder:text-muted-foreground focus-visible:outline-ring min-h-48 w-full resize-y rounded-md border p-3 font-mono text-xs leading-relaxed"
          />
        </div>

        {error && (
          <p role="alert" className="selectable text-destructive text-xs break-words">
            {error}
          </p>
        )}

        {!error && result && (
          <div className="grid gap-2">
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 font-medium",
                  result.valid ? "bg-applied/15 text-applied" : "bg-destructive/15 text-destructive",
                )}
              >
                {result.valid ? <CheckCircle2 className="size-3.5" /> : <CircleX className="size-3.5" />}
                {result.valid
                  ? t("tests.validate.ok", { errors: result.error_count, warnings: result.warning_count })
                  : t("tests.validate.bad", { errors: result.error_count })}
              </span>
              <span className="bg-muted text-muted-foreground rounded-full px-2 py-0.5">
                {t("tests.validate.calls", { n: result.calls?.length ?? 0 })}
              </span>
              <span
                className={cn(
                  "rounded-full px-2 py-0.5",
                  result.has_reporter ? "bg-input-surface text-input-accent" : "bg-pending/15 text-pending",
                )}
              >
                {t(result.has_reporter ? "tests.validate.hasReporter" : "tests.validate.noReporter")}
              </span>
            </div>

            {diagnostics.length > 0 && (
              <ul className="max-h-44 divide-y overflow-y-auto rounded-md border">
                {diagnostics.map((d, i) => (
                  <li key={i} className="selectable grid gap-0.5 px-3 py-2 text-xs">
                    <p className={cn("font-medium break-words", d.severity === "error" ? "text-destructive" : "text-pending")}>
                      {d.line ? `L${d.line} · ` : ""}
                      {d.rule}: {d.message}
                    </p>
                    {d.suggestion && <p className="text-muted-foreground break-words">{d.suggestion}</p>}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        <DialogFooter>
          <DialogClose asChild>
            <Button variant="ghost">{t("common.cancel")}</Button>
          </DialogClose>
          <Button disabled={copying || !!error || !result?.valid} onClick={() => void copyClean()}>
            <Copy className="size-3.5!" />
            {t("tests.validate.copyClean")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
