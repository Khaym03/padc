import { useEffect, useState } from "react"
import { Toaster } from "sonner"

import { Nav } from "@/components/nav"
import { TitleBar } from "@/components/title-bar"
import { api, errorText, onHotkey, onSnapshot, onUpdate, type Theme } from "@/lib/api"
import { handleGlobalHotkey } from "@/lib/copy"
import { useData, useUI, useUpdate } from "@/lib/stores"
import { ActionsScreen } from "@/screens/actions"
import { CheckScreen } from "@/screens/check"
import { ConnectionsScreen } from "@/screens/connections"
import { FlowScreen } from "@/screens/flow"
import { SettingsScreen } from "@/screens/settings"
import { Wizard } from "@/screens/wizard"

function useBackend() {
  const [failure, setFailure] = useState("")
  useEffect(() => {
    // Listen before asking, so nothing that happens in between is lost.
    const offSnapshot = onSnapshot(useData.getState().setSnapshot)
    const offUpdate = onUpdate((s) => useUpdate.setState(s, true))
    const offHotkey = onHotkey(() => void handleGlobalHotkey())
    api
      .start()
      .then((b) => {
        useData.getState().start(b)
        useUpdate.setState(b.update, true)
      })
      .catch((err) => setFailure(errorText(err)))
    return () => {
      offSnapshot()
      offUpdate()
      offHotkey()
    }
  }, [])
  return failure
}

function useDarkMode(theme: Theme): boolean {
  const [system, setSystem] = useState(() => matchMedia("(prefers-color-scheme: dark)").matches)
  useEffect(() => {
    const query = matchMedia("(prefers-color-scheme: dark)")
    const update = () => setSystem(query.matches)
    query.addEventListener("change", update)
    return () => query.removeEventListener("change", update)
  }, [])
  const dark = theme === "dark" || (theme === "system" && system)
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark)
  }, [dark])
  return dark
}

export function App() {
  const failure = useBackend()
  const ready = useData((s) => s.ready)
  const { theme, onboarded, language } = useData((s) => s.preferences)
  const problem = useData((s) => s.snapshot.error)
  const compact = useUI((s) => s.compact)
  const dark = useDarkMode(theme)

  useEffect(() => {
    document.documentElement.lang = language
  }, [language])

  return (
    <div className="flex h-full flex-col">
      <TitleBar showFlow={ready && onboarded} />
      {failure && <p className="selectable text-destructive p-6">{failure}</p>}
      {ready && !onboarded && <Wizard />}
      {ready && onboarded && (
        <div className="flex min-h-0 flex-1">
          {!compact && <Nav />}
          <main className="flex min-w-0 flex-1 flex-col">
            {problem && (
              <p role="alert" className="selectable text-destructive max-h-24 overflow-y-auto border-b px-4 py-2 text-xs whitespace-pre-wrap">
                {problem}
              </p>
            )}
            <CurrentScreen />
          </main>
        </div>
      )}
      <Toaster theme={dark ? "dark" : "light"} position="bottom-right" />
    </div>
  )
}

function CurrentScreen() {
  switch (useUI((s) => s.screen)) {
    case "flow":
      return <FlowScreen />
    case "check":
      return <CheckScreen />
    case "actions":
      return <ActionsScreen />
    case "connections":
      return <ConnectionsScreen />
    case "settings":
      return <SettingsScreen />
  }
}
