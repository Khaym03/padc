import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { RadioCard, RadioGroup } from "@/components/ui/radio-group"
import { api, errorText, type Language, type Preferences, type Scope, type Theme } from "@/lib/api"
import { useT, type Key } from "@/lib/i18n"
import { useData } from "@/lib/stores"

/** Applies a change at once and undoes it if it could not be saved. */
export function useSavePreferences() {
  const t = useT()
  return async (change: Partial<Preferences>) => {
    const before = useData.getState().preferences
    const next = { ...before, ...change }
    useData.getState().setPreferences(next)
    try {
      await api.savePreferences(next)
    } catch (err) {
      useData.getState().setPreferences(before)
      toast.error(t("error.generic"), { description: errorText(err) })
    }
  }
}

export function LanguageChoice() {
  const t = useT()
  const save = useSavePreferences()
  const language = useData((s) => s.preferences.language)
  return (
    <RadioGroup aria-label={t("wizard.language")} className="grid-cols-2" value={language} onValueChange={(v) => void save({ language: v as Language })}>
      <RadioCard value="es">Español</RadioCard>
      <RadioCard value="en">English</RadioCard>
    </RadioGroup>
  )
}

export function ThemeChoice() {
  const t = useT()
  const save = useSavePreferences()
  const theme = useData((s) => s.preferences.theme)
  return (
    <RadioGroup aria-label={t("wizard.theme")} className="grid-cols-3" value={theme} onValueChange={(v) => void save({ theme: v as Theme })}>
      {(["system", "light", "dark"] as const).map((v) => (
        <RadioCard key={v} value={v}>
          {t(`theme.${v}`)}
        </RadioCard>
      ))}
    </RadioGroup>
  )
}

export function ScopeChoice() {
  const t = useT()
  const save = useSavePreferences()
  const scope = useData((s) => s.preferences.subflow_scope)
  return (
    <div className="grid gap-2">
      <RadioGroup aria-label={t("scope.title")} value={scope} onValueChange={(v) => void save({ subflow_scope: v as Scope })}>
        {(["global", "local"] as const).map((v) => (
          <RadioCard key={v} value={v}>
            <span className="flex items-center gap-2 font-medium">
              {t(`scope.${v}`)}
              {v === "global" && <span className="text-applied text-xs font-normal">{t("scope.recommended")}</span>}
            </span>
            <span className="text-muted-foreground mt-0.5 block">{t(`scope.${v}.body` as Key)}</span>
          </RadioCard>
        ))}
      </RadioGroup>
      <p className="text-muted-foreground text-xs">{t("scope.note")}</p>
    </div>
  )
}

export function FolderChoice() {
  const t = useT()
  const dir = useData((s) => s.snapshot.flowsDir)
  return (
    <div className="flex items-center gap-3 rounded-md border py-2 pr-2 pl-3">
      <span className="selectable min-w-0 flex-1 font-mono text-xs break-all">{dir}</span>
      <Button
        variant="secondary"
        size="sm"
        onClick={() => api.pickFlowsDir(t("folder.pick")).catch((err) => toast.error(t("error.generic"), { description: errorText(err) }))}
      >
        {t("common.change")}
      </Button>
    </div>
  )
}
