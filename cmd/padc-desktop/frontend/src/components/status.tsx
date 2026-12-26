import { ArrowDown, Check, Circle, ClipboardCheck, TriangleAlert, type LucideIcon } from "lucide-react"

import { useT } from "@/lib/i18n"
import type { StepStatus } from "@/lib/stores"
import { cn } from "@/lib/utils"

const looks: Record<StepStatus, { icon: LucideIcon; color: string }> = {
  pending: { icon: Circle, color: "text-pending" },
  copied: { icon: ClipboardCheck, color: "text-copied" },
  applied: { icon: Check, color: "text-applied" },
  newer: { icon: ArrowDown, color: "text-muted-foreground" },
  conflict: { icon: TriangleAlert, color: "text-conflict" },
}

export function StatusIcon({ status, className }: { status: StepStatus; className?: string }) {
  const { icon: Icon, color } = looks[status]
  return <Icon className={cn("size-4 shrink-0", color, className)} aria-hidden />
}

export function StatusLabel({ status }: { status: StepStatus }) {
  const t = useT()
  return (
    <span className={cn("flex items-center gap-1.5 text-xs font-medium", looks[status].color)}>
      <StatusIcon status={status} className="size-3.5" />
      {t(`status.${status}`)}
    </span>
  )
}
