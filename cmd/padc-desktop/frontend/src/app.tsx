import { Window } from "@wailsio/runtime"
import { Component, type ErrorInfo, type ReactNode, useEffect, useState } from "react"
import { Toaster } from "sonner"

import { Nav } from "@/components/nav"
import { TitleBar } from "@/components/title-bar"
import { api, errorText, onHotkey, onSnapshot, onTestRun, onUpdate, type Theme } from "@/lib/api"
import { handleGlobalHotkey } from "@/lib/copy"
import { useData, useTestRun, useUI, useUpdate } from "@/lib/stores"
import { ActionsScreen } from "@/screens/actions"
import { CheckScreen } from "@/screens/check"
import { ConnectionsScreen } from "@/screens/connections"
import { FlowScreen } from "@/screens/flow"
import { SettingsScreen } from "@/screens/settings"
import { TestsScreen } from "@/screens/tests"
import { Wizard } from "@/screens/wizard"

function useBackend() {
  const [failure, setFailure] = useState("")
  useEffect(() => {
    // Listen before asking, so nothing that happens in between is lost.
    const offSnapshot = onSnapshot(useData.getState().setSnapshot)
    const offUpdate = onUpdate((s) => useUpdate.setState(s, true))
    const offHotkey = onHotkey(() => void handleGlobalHotkey())
    const offTestRun = onTestRun((p) => useTestRun.setState(p, true))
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
      offTestRun()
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

class AppErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null }

  static getDerivedStateFromError(error: Error) {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Uncaught UI error:", error, info)
  }

  render() {
    if (this.state.error) {
      return (
        <div className="bg-background text-foreground flex h-full flex-col">
          <header className="bg-chrome window-drag flex h-10 shrink-0 items-center justify-between border-b pl-3">
            <span className="font-mono text-sm font-semibold tracking-tight">padc</span>
            <button
              type="button"
              className="window-no-drag hover:bg-accent flex h-full w-11 items-center justify-center text-xs"
              aria-label="Close"
              onClick={() => void Window.Close()}
            >
              ×
            </button>
          </header>
          <main className="flex flex-1 flex-col items-start gap-4 p-6">
            <h1 className="text-lg font-semibold">Unexpected error</h1>
            <p className="selectable text-destructive text-sm break-words">{this.state.error.message || String(this.state.error)}</p>
            <button
              type="button"
              className="border-border bg-secondary text-secondary-foreground hover:bg-accent rounded-md border px-3 py-1.5 text-sm font-medium"
              onClick={() => location.reload()}
            >
              Reload
            </button>
          </main>
        </div>
      )
    }
    return this.props.children
  }
}

export function App() {
  return (
    <AppErrorBoundary>
      <AppContent />
    </AppErrorBoundary>
  )
}

function AppContent() {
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
    case "tests":
      return <TestsScreen />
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
