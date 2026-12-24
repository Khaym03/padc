// Package keymap implements padc's Vim-first keybinding state machine
// supporting numeric counts (5j, 50k, 5gg), multi-key chords (gg, yy, yb, yn, f*),
// and visual selection mode.
//
// Design note on 1..5 vs counts: pressing 1..5 with no active count immediately
// switches views ([1] Flows, [2] Check, [3] I/O, [4] Action KB, [5] Connections).
// Digits 6..9 start a numeric count immediately, and any digit 0..9 extends an
// active count (e.g. 60j, 62G). For arbitrary line jumps such as row 12, use :12.
package keymap

import (
	"fmt"
	"strconv"
)

// Mode represents the current Vim interaction mode.
type Mode int

const (
	ModeNormal Mode = iota
	ModeVisual
)

// Action identifies a logical TUI command produced by Engine.Handle.
type Action int

const (
	ActionNone Action = iota
	ActionMoveDown
	ActionMoveUp
	ActionHalfPageDown
	ActionHalfPageUp
	ActionGoTop
	ActionGoBottom
	ActionFocusLeft
	ActionFocusRight
	ActionToggleFocus
	ActionViewFlows
	ActionViewCheck
	ActionViewIO
	ActionViewKB
	ActionViewConnections
	ActionStartSearch
	ActionSearchNext
	ActionSearchPrev
	ActionOpenPalette
	ActionOpenHelp
	ActionOpenThemePicker
	ActionCycleDensity
	ActionToggleVisual
	ActionToggleVisualLine
	ActionYankClip
	ActionYankDescription
	ActionYankDefaultValue
	ActionYankBootstrap
	ActionYankNextModified
	ActionLearnClip
	ActionExportSelected
	ActionExportAll
	ActionRunCheck
	ActionBuildContext
	ActionUpdateKB
	ActionRenameFlow
	ActionActivate
	ActionFilterErrors
	ActionFilterModified
	ActionFilterConflicts
	ActionFilterAll
	ActionTogglePending
	ActionToggleSidebar
	ActionCancel
	ActionQuit
)

// Result contains the dispatched Action and optional numeric count.
type Result struct {
	Action   Action
	Count    int
	HasCount bool
}

// EffectiveCount returns Count when explicitly entered, otherwise 1.
func (r Result) EffectiveCount() int {
	if r.Count > 0 {
		return r.Count
	}
	return 1
}

// Engine tracks Vim interaction mode, numeric count prefix, and pending chord state.
type Engine struct {
	mode         Mode
	countBuf     string
	pendingChord string
}

// New returns a fresh Engine in ModeNormal.
func New() *Engine {
	return &Engine{mode: ModeNormal}
}

// Mode returns the current interaction mode.
func (e *Engine) Mode() Mode {
	return e.mode
}

// SetMode updates the current interaction mode.
func (e *Engine) SetMode(m Mode) {
	e.mode = m
}

// Reset clears any pending count and chord state.
func (e *Engine) Reset() {
	e.countBuf = ""
	e.pendingChord = ""
}

// PendingHint returns a discrete status-bar hint while waiting on a chord or count.
func (e *Engine) PendingHint() string {
	switch e.pendingChord {
	case "g":
		if e.countBuf != "" {
			return fmt.Sprintf("%sg → [g] goto line %s", e.countBuf, e.countBuf)
		}
		return "g → [g] top"
	case "y":
		return "y → [y] clip/name  [d] desc  [v] default  [b] bootstrap  [n] next modified"
	case "f":
		return "f → [e] errors  [m] modified/module  [c] conflicts  [a] all  [f] sidebar"
	}
	if e.countBuf != "" {
		return "count: " + e.countBuf
	}
	return ""
}

// Handle consumes one Bubble Tea key string and returns the resulting Action and count.
func (e *Engine) Handle(key string) Result {
	if key == "esc" {
		if e.pendingChord != "" || e.countBuf != "" {
			e.Reset()
			return Result{Action: ActionNone}
		}
		if e.mode == ModeVisual {
			e.mode = ModeNormal
			return Result{Action: ActionCancel}
		}
		return Result{Action: ActionCancel}
	}

	if e.pendingChord != "" {
		chord := e.pendingChord
		e.pendingChord = ""
		count, hasCount := e.consumeCount()

		switch chord {
		case "g":
			if key == "g" {
				return Result{Action: ActionGoTop, Count: count, HasCount: hasCount}
			}
		case "y":
			switch key {
			case "y", "enter":
				return Result{Action: ActionYankClip, Count: count, HasCount: hasCount}
			case "d":
				return Result{Action: ActionYankDescription, Count: count, HasCount: hasCount}
			case "v":
				return Result{Action: ActionYankDefaultValue, Count: count, HasCount: hasCount}
			case "b":
				return Result{Action: ActionYankBootstrap, Count: count, HasCount: hasCount}
			case "n":
				return Result{Action: ActionYankNextModified, Count: count, HasCount: hasCount}
			}
		case "f":
			switch key {
			case "e":
				return Result{Action: ActionFilterErrors}
			case "m":
				return Result{Action: ActionFilterModified}
			case "c":
				return Result{Action: ActionFilterConflicts}
			case "a":
				return Result{Action: ActionFilterAll}
			case "f":
				return Result{Action: ActionToggleSidebar}
			}
		}
		return Result{Action: ActionNone}
	}

	// Digit handling: 1..5 switch tabs when no count is active; 6..9 start counts; 0..9 extend active count.
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		if e.countBuf == "" {
			switch key[0] {
			case '1':
				return Result{Action: ActionViewFlows}
			case '2':
				return Result{Action: ActionViewCheck}
			case '3':
				return Result{Action: ActionViewIO}
			case '4':
				return Result{Action: ActionViewKB}
			case '5':
				return Result{Action: ActionViewConnections}
			case '0':
				return Result{Action: ActionGoTop}
			default:
				e.countBuf = key
				return Result{Action: ActionNone}
			}
		}
		if len(e.countBuf) < 4 {
			e.countBuf += key
		}
		return Result{Action: ActionNone}
	}

	switch key {
	case "g":
		e.pendingChord = "g"
		return Result{Action: ActionNone}
	case "y":
		e.pendingChord = "y"
		return Result{Action: ActionNone}
	case "f":
		e.pendingChord = "f"
		return Result{Action: ActionNone}
	}

	count, hasCount := e.consumeCount()
	res := func(a Action) Result {
		return Result{Action: a, Count: count, HasCount: hasCount}
	}

	switch key {
	case "j", "down":
		return res(ActionMoveDown)
	case "k", "up":
		return res(ActionMoveUp)
	case "ctrl+d", "pgdown":
		return res(ActionHalfPageDown)
	case "ctrl+u", "pgup":
		return res(ActionHalfPageUp)
	case "G":
		return res(ActionGoBottom)
	case "h", "left":
		return res(ActionFocusLeft)
	case "l", "right":
		return res(ActionFocusRight)
	case "tab":
		return res(ActionToggleFocus)
	case "/":
		return res(ActionStartSearch)
	case "n":
		return res(ActionSearchNext)
	case "N":
		return res(ActionSearchPrev)
	case ":", "ctrl+p":
		return res(ActionOpenPalette)
	case "?":
		return res(ActionOpenHelp)
	case "T":
		return res(ActionOpenThemePicker)
	case "D":
		return res(ActionCycleDensity)
	case "v":
		if e.mode == ModeVisual {
			e.mode = ModeNormal
		} else {
			e.mode = ModeVisual
		}
		return res(ActionToggleVisual)
	case "V":
		if e.mode == ModeVisual {
			e.mode = ModeNormal
		} else {
			e.mode = ModeVisual
		}
		return res(ActionToggleVisualLine)
	case "L":
		return res(ActionLearnClip)
	case "e":
		return res(ActionExportSelected)
	case "E":
		return res(ActionExportAll)
	case "c":
		return res(ActionRunCheck)
	case "x":
		return res(ActionBuildContext)
	case "u":
		return res(ActionUpdateKB)
	case "r":
		return res(ActionRenameFlow)
	case "p":
		return res(ActionTogglePending)
	case "enter":
		return res(ActionActivate)
	case "q", "ctrl+c":
		return res(ActionQuit)
	default:
		return Result{Action: ActionNone}
	}
}

func (e *Engine) consumeCount() (int, bool) {
	if e.countBuf == "" {
		return 0, false
	}
	n, err := strconv.Atoi(e.countBuf)
	e.countBuf = ""
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
