import { Window } from "@wailsio/runtime"
import {
  ArrowDownToLine,
  Check,
  ChevronDown,
  Copy,
  Keyboard,
  Minus,
  PanelRightClose,
  PanelRightOpen,
  Pin,
  PinOff,
  Plus,
  RotateCw,
  Square,
  TriangleAlert,
  X,
} from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { api, errorText } from "@/lib/api"
import { useT } from "@/lib/i18n"
import { currentFlow, useData, useUI, useUpdate } from "@/lib/stores"
import { cn } from "@/lib/utils"

async function toggleCompactMode(): Promise<void> {
  const ui = useUI.getState()
  if (!ui.compact) {
    const [size, maximised] = await Promise.all([
      Window.Size().catch(() => ({ width: 1080, height: 740 })),
      Window.IsMaximised().catch(() => false),
    ])
    const wasPinned = ui.pinned
    ui.setSavedWindow({ width: size.width, height: size.height, maximised, wasPinned })
    if (maximised) await Window.UnMaximise().catch(() => undefined)
    await Window.SetMinSize(320, 320).catch(() => undefined)
    await Window.SetSize(380, 560).catch(() => undefined)
    await Window.SetAlwaysOnTop(true).catch(() => undefined)
    ui.setPinned(true)
    ui.setCompact(true)
    ui.go("flow")
    return
  }

  const saved = ui.savedWindow
  const restorePin = saved?.wasPinned ?? false
  await Window.SetMinSize(440, 480).catch(() => undefined)
  await Window.SetSize(saved?.width || 1080, saved?.height || 740).catch(() => undefined)
  if (saved?.maximised) await Window.Maximise().catch(() => undefined)
  await Window.SetAlwaysOnTop(restorePin).catch(() => undefined)
  ui.setPinned(restorePin)
  ui.setCompact(false)
  ui.setSavedWindow(null)
}

export function TitleBar({ showFlow }: { showFlow: boolean }) {
  const compact = useUI((s) => s.compact)
  return (
    <header
      className="bg-chrome window-drag flex h-10 shrink-0 items-center border-b pl-3"
      onDoubleClick={(e) => {
        if (e.target !== e.currentTarget) return
        if (compact) void toggleCompactMode()
        else void Window.ToggleMaximise()
      }}
    >
      <span className="font-mono text-sm font-semibold tracking-tight">padc</span>
      {showFlow && <FlowPicker />}
      <div className="pointer-events-none min-w-2 flex-1" />
      {!compact && <UpdateButton />}
      {showFlow && <CompanionControls />}
      <WindowControls compact={compact} />
    </header>
  )
}

function CompanionControls() {
  const t = useT()
  const hotkey = useData((s) => s.hotkey)
  const pinned = useUI((s) => s.pinned)
  const compact = useUI((s) => s.compact)
  const [hotkeyBusy, setHotkeyBusy] = useState(false)

  const togglePin = async () => {
    const next = !pinned
    await Window.SetAlwaysOnTop(next).catch(() => undefined)
    useUI.getState().setPinned(next)
  }

  const toggleHotkey = async () => {
    if (hotkeyBusy) return
    setHotkeyBusy(true)
    const next = !hotkey.enabled
    try {
      const updated = await api.setHotkey(next)
      useData.getState().setHotkey(updated)
      toast.success(t(updated.enabled ? "hotkey.enabled" : "hotkey.disabled", { combo: updated.combo || "Ctrl+Shift+Space" }))
    } catch (err) {
      toast.error(t("hotkey.failed"), { description: errorText(err) })
    } finally {
      setHotkeyBusy(false)
    }
  }

  const btn = "window-no-drag hover:bg-accent flex h-full w-8 items-center justify-center -outline-offset-2! [&_svg]:size-3.5 transition-colors"
  const combo = hotkey.combo || "Ctrl+Shift+Space"
  return (
    <div className="flex h-full shrink-0 items-center border-r pr-0.5 mr-0.5">
      {hotkey.supported && (
        <button
          type="button"
          className={cn(btn, hotkey.enabled && "bg-input-surface text-input-accent hover:bg-input-surface/80")}
          aria-pressed={hotkey.enabled}
          aria-label={t(hotkey.enabled ? "hotkey.disable" : "hotkey.enable", { combo })}
          title={t(hotkey.enabled ? "hotkey.disable" : "hotkey.enable", { combo })}
          disabled={hotkeyBusy}
          onClick={() => void toggleHotkey()}
        >
          <Keyboard />
        </button>
      )}
      <button
        type="button"
        className={cn(btn, compact && "bg-accent text-foreground")}
        aria-pressed={compact}
        aria-label={t(compact ? "window.expand" : "window.compact")}
        title={t(compact ? "window.expand" : "window.compact")}
        onClick={() => void toggleCompactMode()}
      >
        {compact ? <PanelRightOpen /> : <PanelRightClose />}
      </button>
      <button
        type="button"
        className={cn(btn, pinned && "bg-accent text-foreground")}
        aria-pressed={pinned}
        aria-label={t(pinned ? "window.unpin" : "window.pin")}
        title={t(pinned ? "window.unpin" : "window.pin")}
        onClick={() => void togglePin()}
      >
        {pinned ? <PinOff /> : <Pin />}
      </button>
    </div>
  )
}

function FlowPicker() {
  const t = useT()
  const flows = useData((s) => s.snapshot.flows)
  const name = useUI((s) => s.flow)
  const { openFlow, setAdding, go } = useUI.getState()
  const flow = currentFlow(flows, name)
  if (!flow) return null

  return (
    <>
      <span className="text-muted-foreground mx-2">/</span>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className="window-no-drag min-w-0 shrink px-2 text-sm" aria-label={`${t("flow.pick")}: ${flow.name}`}>
            <span className="truncate">{flow.name}</span>
            <ChevronDown className="text-muted-foreground" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-w-80">
          {flows.map((f) => (
            <DropdownMenuItem key={f.dir} onSelect={() => openFlow(f.name)}>
              <Check className={cn(f.name !== flow.name && "invisible")} />
              <span className="min-w-0 flex-1 truncate">{f.name}</span>
              {f.pending > 0 && <span className="text-pending text-xs tabular-nums">{f.pending}</span>}
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem
            onSelect={() => {
              go("flow")
              setAdding(true)
            }}
          >
            <Plus />
            {t("flow.add")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

/** Nothing while up to date; the download happens by itself and only the restart needs the user. */
function UpdateButton() {
  const t = useT()
  const { state, version, percent } = useUpdate()
  const [restarting, setRestarting] = useState(false)

  if (state === "downloading") {
    return (
      <span className="text-muted-foreground pointer-events-none mr-2 flex items-center gap-1.5 text-xs tabular-nums">
        <ArrowDownToLine className="size-3.5" />
        <span className="max-sm:sr-only">{t("update.downloading", { version: version ?? "", percent })}</span>
        <span className="sm:hidden">{percent}%</span>
      </span>
    )
  }
  if (state === "ready") {
    return (
      <Button
        size="sm"
        className="window-no-drag mr-2"
        disabled={restarting}
        onClick={() => {
          setRestarting(true)
          api.restartToUpdate().catch((err) => {
            setRestarting(false)
            toast.error(t("update.failed"), { description: errorText(err) })
          })
        }}
      >
        <RotateCw className={cn("size-3.5!", restarting && "animate-spin")} />
        {t("update.restart")}
      </Button>
    )
  }
  if (state === "failed") {
    return (
      <Button variant="ghost" size="sm" className="window-no-drag text-destructive mr-2" onClick={() => useUI.getState().go("settings")}>
        <TriangleAlert className="size-3.5!" />
        {t("update.failed")}
      </Button>
    )
  }
  return null
}

function WindowControls({ compact }: { compact: boolean }) {
  const t = useT()
  const [maximised, setMaximised] = useState(false)
  useEffect(() => {
    const update = () => void Window.IsMaximised().then(setMaximised, () => undefined)
    update()
    addEventListener("resize", update)
    return () => removeEventListener("resize", update)
  }, [])

  const button = "window-no-drag hover:bg-accent flex h-full w-11 items-center justify-center -outline-offset-2! [&_svg]:size-3.5"
  return (
    <div className="flex h-full shrink-0">
      <button type="button" className={button} aria-label={t("window.minimize")} onClick={() => void Window.Minimise()}>
        <Minus />
      </button>
      {!compact && (
        <button type="button" className={button} aria-label={t("window.maximize")} onClick={() => void Window.ToggleMaximise()}>
          {maximised ? <Copy className="-scale-x-100" /> : <Square className="size-3!" />}
        </button>
      )}
      <button type="button" className={cn(button, "hover:bg-[#c42b1c] hover:text-white")} aria-label={t("window.close")} onClick={() => void Window.Close()}>
        <X />
      </button>
    </div>
  )
}
