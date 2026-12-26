import type { ReactNode } from "react"
import { toast } from "sonner"

import { FolderChoice, LanguageChoice, ScopeChoice, ThemeChoice } from "@/components/preferences"
import { Button } from "@/components/ui/button"
import { api, errorText } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { useData, useUpdate } from "@/lib/stores"

export function SettingsScreen() {
  const t = useT()
  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="grid w-full max-w-2xl grid-cols-1 gap-7 p-6 pb-10">
        <h1 className="text-lg font-semibold">{t("nav.settings")}</h1>
        <Updates />
        <Section title={t("settings.appearance")}>
          <LanguageChoice />
          <ThemeChoice />
        </Section>
        <Section title={t("scope.title")}>
          <ScopeChoice />
        </Section>
        <Section title={t("folder.title")} body={t("folder.body")}>
          <FolderChoice />
        </Section>
        <CLI />
      </div>
    </div>
  )
}

function Updates() {
  const t = useT()
  const version = useData((s) => s.version)
  const u = useUpdate()
  const fail = (err: unknown) => void toast.error(t("update.failed"), { description: errorText(err) })
  const text = {
    idle: u.checkedAt ? t("update.current") : "",
    checking: t("update.checking"),
    downloading: t("update.downloading", { version: u.version ?? "", percent: u.percent }),
    ready: t("update.ready", { version: u.version ?? "" }),
    failed: t("update.failed"),
    disabled: t("update.disabled"),
  }[u.state]

  return (
    <Section title={t("settings.updates")}>
      <div className="grid gap-3 rounded-md border p-3">
        <div aria-live="polite">
          <p className="font-medium">{t("settings.version", { version })}</p>
          <p className={u.state === "failed" ? "text-destructive" : "text-muted-foreground"}>{text}</p>
          {u.error && <p className="selectable text-muted-foreground mt-1 text-xs break-words">{u.error}</p>}
        </div>
        {u.state !== "disabled" && u.state !== "downloading" && (
          <div className="flex flex-wrap gap-2">
            {u.state === "ready" ? (
              <Button size="sm" onClick={() => void api.restartToUpdate().catch(fail)}>
                {t("update.restart")}
              </Button>
            ) : (
              <Button variant="secondary" size="sm" disabled={u.state === "checking"} onClick={() => void api.checkForUpdates().catch(fail)}>
                {t(u.state === "failed" ? "update.retry" : "update.check")}
              </Button>
            )}
            {u.state === "failed" && (
              <Button variant="ghost" size="sm" onClick={() => void api.openReleases().catch(fail)}>
                {t("update.manual")}
              </Button>
            )}
          </div>
        )}
      </div>
    </Section>
  )
}

function CLI() {
  const t = useT()
  const cli = useData((s) => s.cli)
  return (
    <Section title={t("settings.cli")}>
      <p className="selectable text-muted-foreground break-words">{cli.installed ? t("settings.cli.ok", { path: cli.path }) : t("settings.cli.missing")}</p>
      {cli.installed && cli.otherPath && <p className="selectable text-pending break-words">{t("settings.cli.other", { path: cli.otherPath })}</p>}
    </Section>
  )
}

function Section({ title, body, children }: { title: string; body?: string; children: ReactNode }) {
  return (
    <section className="grid gap-2">
      <h2 className="font-medium">{title}</h2>
      {body && <p className="text-muted-foreground">{body}</p>}
      {children}
    </section>
  )
}
