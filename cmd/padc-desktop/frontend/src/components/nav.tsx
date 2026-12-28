import { BookOpen, FlaskConical, ListChecks, Plug, Settings, ShieldCheck, type LucideIcon } from "lucide-react"

import { useT, type Key } from "@/lib/i18n"
import { currentFlow, useData, useUI, type Screen } from "@/lib/stores"
import { cn } from "@/lib/utils"

const items: { screen: Screen; label: Key; icon: LucideIcon }[] = [
  { screen: "flow", label: "nav.flow", icon: ListChecks },
  { screen: "tests", label: "nav.tests", icon: FlaskConical },
  { screen: "check", label: "nav.check", icon: ShieldCheck },
  { screen: "actions", label: "nav.actions", icon: BookOpen },
  { screen: "connections", label: "nav.connections", icon: Plug },
  { screen: "settings", label: "nav.settings", icon: Settings },
]

export function Nav() {
  const t = useT()
  const active = useUI((s) => s.screen)
  const flow = currentFlow(
    useData((s) => s.snapshot.flows),
    useUI((s) => s.flow),
  )

  return (
    <nav className="bg-chrome flex w-12 shrink-0 flex-col gap-1 border-r p-1.5 md:w-40">
      {items.map(({ screen, label, icon: Icon }) => (
        <button
          key={screen}
          type="button"
          aria-current={active === screen ? "page" : undefined}
          onClick={() => useUI.getState().go(screen)}
          title={t(label)}
          className={cn(
            "relative flex h-9 items-center gap-2.5 rounded-md px-2.5 text-left transition-colors",
            active === screen ? "bg-accent font-medium" : "text-muted-foreground hover:text-foreground hover:bg-accent/60",
            screen === "settings" && "mt-auto",
          )}
        >
          <Icon className="size-4 shrink-0" />
          <span className="max-md:sr-only">{t(label)}</span>
          {screen === "tests" && !!flow?.testsFailed && (
            <span
              className={cn(
                "bg-destructive/12 text-destructive ring-destructive/20 inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] font-medium tabular-nums ring-1 ring-inset",
                "max-md:absolute max-md:top-0.5 max-md:right-0.5 max-md:h-4 max-md:min-w-4 max-md:px-1 max-md:text-[10px] md:ml-auto",
              )}
            >
              {flow.testsFailed > 99 ? "99+" : flow.testsFailed}
            </span>
          )}
          {screen === "check" && !!flow?.errors && (
            <span
              className={cn(
                "bg-destructive/12 text-destructive ring-destructive/20 inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] font-medium tabular-nums ring-1 ring-inset",
                "max-md:absolute max-md:top-0.5 max-md:right-0.5 max-md:h-4 max-md:min-w-4 max-md:px-1 max-md:text-[10px] md:ml-auto",
              )}
            >
              {flow.errors > 99 ? "99+" : flow.errors}
            </span>
          )}
        </button>
      ))}
    </nav>
  )
}
