import { useState } from "react"

import { DetectFlows } from "@/components/detect"
import { FolderChoice, LanguageChoice, ScopeChoice, ThemeChoice, useSavePreferences } from "@/components/preferences"
import { Button } from "@/components/ui/button"
import { useT } from "@/lib/i18n"
import { useData, useUI } from "@/lib/stores"

const TOTAL = 3

export function Wizard() {
  const t = useT()
  const save = useSavePreferences()
  const [step, setStep] = useState(1)
  const hasFlows = useData((s) => s.snapshot.flows.length > 0)

  return (
    <main className="min-h-0 flex-1 overflow-y-auto">
      <div className="mx-auto flex min-h-full max-w-lg flex-col px-6 py-10">
        <p className="text-muted-foreground mb-6 text-xs">{t("wizard.step", { n: step, total: TOTAL })}</p>

        {step === 1 && (
          <section className="grid gap-6">
            <header className="grid gap-2">
              <h1 className="text-2xl font-semibold">{t("wizard.welcome")}</h1>
              <p className="text-muted-foreground">{t("wizard.welcome.body")}</p>
            </header>
            <Group title={t("wizard.language")}>
              <LanguageChoice />
            </Group>
            <Group title={t("wizard.theme")}>
              <ThemeChoice />
            </Group>
          </section>
        )}

        {step === 2 && (
          <section className="grid gap-6">
            <h1 className="text-2xl font-semibold">{t("wizard.prefs")}</h1>
            <Group title={t("scope.title")}>
              <ScopeChoice />
            </Group>
            <Group title={t("folder.title")} body={t("folder.body")}>
              <FolderChoice />
            </Group>
          </section>
        )}

        {step === 3 && (
          <section className="grid gap-6">
            <h1 className="text-2xl font-semibold">{t("wizard.pad")}</h1>
            <DetectFlows onAdded={(folder) => useUI.setState({ flow: folder })} />
          </section>
        )}

        <footer className="mt-auto flex justify-between pt-10">
          <Button variant="ghost" className={step === 1 ? "invisible" : ""} onClick={() => setStep(step - 1)}>
            {t("common.back")}
          </Button>
          {step < TOTAL ? (
            <Button onClick={() => setStep(step + 1)}>{t("common.next")}</Button>
          ) : (
            <Button variant={hasFlows ? "default" : "outline"} onClick={() => void save({ onboarded: true })}>
              {t(hasFlows ? "wizard.finish" : "wizard.skip")}
            </Button>
          )}
        </footer>
      </div>
    </main>
  )
}

function Group({ title, body, children }: { title: string; body?: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-2">
      <h2 className="font-medium">{title}</h2>
      {body && <p className="text-muted-foreground">{body}</p>}
      {children}
    </div>
  )
}
