import { GraduationCap } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useT } from "@/lib/i18n"
import { currentFlow, useData, useUI } from "@/lib/stores"
import { useLearn } from "./flow"

export function ConnectionsScreen() {
  const t = useT()
  const learn = useLearn()
  const connections = useData((s) => s.snapshot.connections)
  const flow = currentFlow(
    useData((s) => s.snapshot.flows),
    useUI((s) => s.flow),
  )

  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="grid w-full grid-cols-1 gap-5 p-6">
        <header className="grid justify-items-start gap-3">
          <h1 className="text-lg font-semibold">{t("nav.connections")}</h1>
          <p className="text-muted-foreground">{t("connections.how")}</p>
          <Button variant="secondary" onClick={() => void learn(flow?.name ?? "")}>
            <GraduationCap />
            {t("connections.learn")}
          </Button>
        </header>
        {connections.length === 0 ? (
          <p className="text-muted-foreground">{t("connections.empty")}</p>
        ) : (
          <ul className="divide-y rounded-md border">
            {connections.map((c) => (
              <li key={c.InternalId} className="selectable px-3 py-2.5">
                <p className="font-medium">{c.DisplayName || c.ConnectorId}</p>
                <p className="text-muted-foreground mt-0.5 text-xs break-all">
                  {c.ConnectorId} · {t("connections.id")} <span className="font-mono">{c.InternalId}</span>
                </p>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}
