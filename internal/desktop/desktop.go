// Package desktop is the backend of the padc desktop app. It keeps one snapshot of every exported
// flow, refreshes it when PAD or the AI changes something, and pushes it to the UI, which only draws it.
//
// It does not import Wails so it can be tested without a window; cmd/padc-desktop connects both.
package desktop

import (
	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/steps"
)

// Events pushed to the UI.
const (
	EventSnapshot = "padc:snapshot" // Payload: Snapshot.
	EventUpdate   = "padc:update"   // Payload: UpdateStatus.
	EventHotkey   = "padc:hotkey"   // Global copy-next hotkey pressed.
	EventTestRun  = "padc:test-run" // Payload: TestRunProgress.
)

// TestRunProgress reports start/finish of a PAD test run triggered from the desktop app.
type TestRunProgress struct {
	Flow    string                 `json:"flow"`
	TestID  string                 `json:"testId,omitempty"`
	Running bool                   `json:"running"`
	Report  *service.TestRunReport `json:"report,omitempty"`
}

// HotkeyStatus reports whether the global copy-next hotkey is available and armed.
type HotkeyStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Combo     string `json:"combo"`
}

// Snapshot is the whole state the UI draws. Revision grows with every change, so a late
// snapshot can be recognized and dropped.
type Snapshot struct {
	Revision    int                      `json:"revision"`
	FlowsDir    string                   `json:"flowsDir"`
	Flows       []Flow                   `json:"flows"`
	Detected    []DetectedFlow           `json:"detected"`
	Connections []clippack.ConnectionRef `json:"connections"`
	KB          kb.SourceInfo            `json:"kb"`
	Error       string                   `json:"error,omitempty"`
}

// Flow is one exported flow with the ordered steps to apply in PAD.
type Flow struct {
	Name        string                 `json:"name"`
	ID          string                 `json:"id"`
	Dir         string                 `json:"dir"`
	Description string                 `json:"description"`
	InPAD       bool                   `json:"inPad"` // PAD still has it in its local cache.
	State       service.UnitState      `json:"state"`
	Pending     int                    `json:"pending"`
	Errors      int                    `json:"errors"`
	Warnings    int                    `json:"warnings"`
	Steps       []Step                 `json:"steps"`
	Diagnostics []robin.Diagnostic     `json:"diagnostics"`
	Tests       []service.TestCaseInfo `json:"tests"`
	TestsFailed int                    `json:"testsFailed"`
}

// Step is one thing to apply in PAD: a variable, a subflow, or Main.
type Step struct {
	Key          string                `json:"key"`
	Kind         string                `json:"kind"` // "variable", "subflow" or "main".
	Name         string                `json:"name"`
	Direction    string                `json:"direction,omitempty"`
	Scope        string                `json:"scope,omitempty"`
	PADScope     string                `json:"padScope,omitempty"`
	ScopeChanged bool                  `json:"scopeChanged,omitempty"`
	CodeChanged  bool                  `json:"codeChanged,omitempty"`
	ParamIssues  []service.ParamIssue  `json:"paramIssues,omitempty"`
	Mistake      *service.PasteMistake `json:"mistake,omitempty"`
	Description  string                `json:"description,omitempty"`
	State        service.UnitState     `json:"state"`
	Pending      bool                  `json:"pending"`
	Copied       bool                  `json:"copied"` // Its current content was copied; waiting for PAD to save it.
	HasCode      bool                  `json:"hasCode"`
	RelPath      string                `json:"relPath,omitempty"`
	Errors       int                   `json:"errors"`
	Warnings     int                   `json:"warnings"`
	Start        int                   `json:"start"` // First field worth copying.
	Fields       []Field               `json:"fields"`
}

// Field is one copyable value of a step.
type Field struct {
	Label   string            `json:"label"`
	Value   string            `json:"value"`
	Code    bool              `json:"code"`
	Ref     bool              `json:"ref"` // Shown for reference: chosen in PAD rather than pasted.
	Status  steps.FieldStatus `json:"status,omitempty"`
	PADName string            `json:"padName,omitempty"`
	PADDir  string            `json:"padDir,omitempty"`
}

// DetectedFlow is a flow found in PAD's local cache, most recently saved first.
type DetectedFlow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Named    bool   `json:"named"` // False when PAD's cache only has the GUID.
	Subflows int    `json:"subflows"`
	ModTime  string `json:"modTime"`
	Added    bool   `json:"added"`
}
