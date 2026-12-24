package views

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

func TestAllViewsRenderAndNavigate(t *testing.T) {
	st := theme.Build("muted-slate", "normal")
	status := &service.StatusReport{
		Flows: []service.FlowStatus{
			{
				FlowName: "Orders",
				FlowID:   "g-1",
				Dir:      t.TempDir(),
				Units: []service.UnitStatus{
					{Name: "Main", RelPath: "Main.robin", State: service.StateSynced},
					{Name: "Worker", RelPath: "subflows/Worker.robin", State: service.StateModified},
				},
			},
		},
	}
	check := &service.CheckReport{
		Flows: []service.CheckFlowReport{
			{
				FlowName: "Orders",
				Units: []service.CheckUnitReport{
					{Name: "Main", RelPath: "Main.robin", ErrorCount: 0},
					{
						Name:       "Worker",
						RelPath:    "subflows/Worker.robin",
						ErrorCount: 1,
						Diagnostics: []robin.Diagnostic{
							{Layer: robin.LayerSyntax, Severity: robin.SeverityError, Line: 3, Rule: "lone-percent", Message: "bad %", Suggestion: "use %%"},
						},
					},
				},
			},
		},
	}

	fv := NewFlowsView()
	fv.SetData(status, check, nil)
	// Single flow auto-enters into subflows and shows clean subflow names (no "Orders / Worker").
	if fv.InFlowList() || fv.ActiveFlow() != "Orders" {
		t.Fatalf("expected auto-enter into single flow Orders, got inList=%v active=%q", fv.InFlowList(), fv.ActiveFlow())
	}
	fv.ToggleSidebar()
	rendered := fv.View(120, 30, FocusLeft, st)
	if !strings.Contains(rendered, "Orders") || !strings.Contains(rendered, "Worker") || !strings.Contains(rendered, "Filters") {
		t.Fatalf("unexpected FlowsView render:\n%s", rendered)
	}
	if strings.Contains(rendered, "Orders / Worker") {
		t.Fatalf("subflow rows should not repeat flow prefix:\n%s", rendered)
	}
	if !fv.BackToFlows() || !fv.InFlowList() {
		t.Fatal("expected BackToFlows() to return to flow list")
	}
	if flowListView := fv.View(120, 30, FocusLeft, st); !strings.Contains(flowListView, "Projects / Flows") {
		t.Fatalf("expected flow selector title in flow list view:\n%s", flowListView)
	}
	if !fv.EnterFlow() || fv.InFlowList() {
		t.Fatal("expected EnterFlow() to drill back into Orders")
	}
	if mod, ok := fv.NextPendingUnit(); !ok || mod.Name != "Worker" {
		t.Fatalf("expected NextPendingUnit -> Worker, got %+v ok=%v", mod, ok)
	}
	fv.SetFilter(FilterErrors)
	if fv.RowCount() != 1 {
		t.Fatalf("FilterErrors row count = %d, want 1", fv.RowCount())
	}

	// Multiple flows start in the top-level project selector.
	multiStatus := &service.StatusReport{
		Flows: []service.FlowStatus{
			status.Flows[0],
			{FlowName: "Billing", FlowID: "g-2", Dir: t.TempDir(), Units: []service.UnitStatus{{Name: "Main", RelPath: "Main.robin", State: service.StateSynced}}},
		},
	}
	fvMulti := NewFlowsView()
	fvMulti.SetData(multiStatus, nil, nil)
	if !fvMulti.InFlowList() || fvMulti.RowCount() != 2 {
		t.Fatalf("multi-flow view should start in flow list with 2 flows, got inList=%v count=%d", fvMulti.InFlowList(), fvMulti.RowCount())
	}
	fvMulti.Move(1, FocusLeft)
	if !fvMulti.EnterFlow() || fvMulti.ActiveFlow() != "Billing" {
		t.Fatalf("expected EnterFlow -> Billing, got %q", fvMulti.ActiveFlow())
	}

	cv := NewCheckView()
	cv.SetReport(check)
	if cur, ok := cv.Selected(); !ok || cur.UnitName != "Worker" {
		t.Fatalf("expected severity-sorted top unit Worker, got %+v", cur)
	}
	if got := cv.View(100, 24, FocusRight, st); !strings.Contains(got, "[SYNTAX]") || !strings.Contains(got, "use %%") {
		t.Fatalf("unexpected CheckView render:\n%s", got)
	}

	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded error = %v", err)
	}
	kv := NewKBView()
	kv.SetIndex(idx)
	kv.SetSearch("Excel.LaunchExcel.Launch")
	if got := kv.View(120, 30, FocusLeft, st); !strings.Contains(got, "Excel.LaunchExcel") {
		t.Fatalf("unexpected KBView render:\n%s", got)
	}
	if !kv.JumpToSibling() {
		t.Fatal("expected JumpToSibling to succeed on Excel.LaunchExcel.Launch")
	}

	conv := NewConnectionsView()
	conv.SetData(
		[]clippack.ConnectionRef{{InternalID: "c-1", ConnectorID: "/providers/Microsoft.PowerApps/apis/shared_mail", DisplayName: "Mail"}},
		[]service.AliasEntry{{GUID: "g-1", Name: "Orders"}},
		idx.Info(),
	)
	if got := conv.View(120, 30, FocusLeft, st); !strings.Contains(got, "Mail") || !strings.Contains(got, "v3.5.1") {
		t.Fatalf("unexpected ConnectionsView render:\n%s", got)
	}

	ioRep := &service.FlowIOReport{
		Flows: []service.FlowIOContract{
			{
				FlowName:    "Orders",
				HasManifest: true,
				Inputs: []service.IOVariable{
					{Name: "InConfig", ExternalName: "InConfig", Direction: "Input", DataType: "Text", Optional: true, DefaultValue: "cfg.json", Description: "Config path", State: service.StateNew, Source: "flow.io.json"},
				},
				Outputs: []service.IOVariable{
					{Name: "OutOk", ExternalName: "OutOk", Direction: "Output", DataType: "Boolean", Optional: false, Description: "Success flag", State: service.StateSynced, Source: "merged"},
				},
				Subflows: []service.IOSubflow{
					{Name: "SF_Load", File: "subflows/SF_Load.robin", Description: "Load config", InputParams: []string{"ConfigPath"}, OutputParams: []string{"Cfg", "Err"}, State: service.StateSynced, Source: "merged"},
				},
			},
		},
	}
	iov := NewIOView()
	iov.SetData(ioRep, "Orders")
	renderedIO := iov.View(120, 30, FocusLeft, st)
	for _, want := range []string{"INPUTS (1)", "InConfig", "OPT", "Default Value:", "cfg.json", "OUTPUTS (1)", "OutOk", "SUBFLOWS (1)", "SF_Load", "1in 2out"} {
		if !strings.Contains(renderedIO, want) {
			t.Fatalf("expected %q in IOView render:\n%s", want, renderedIO)
		}
	}
	if lbl := iov.CycleFilter(); lbl != "INPUTS" {
		t.Fatalf("expected INPUTS filter, got %q", lbl)
	}
	iov.Move(1, FocusRight)
	if f, ok := iov.SelectedField(); !ok || f.Label != "External Name" {
		t.Fatalf("expected field cursor on External Name, got %+v ok=%v", f, ok)
	}
	iov.SetFilter(IOFilterSubflows)
	if sf, ok := iov.SelectedItem(); !ok || sf.Name != "SF_Load" {
		t.Fatalf("expected SF_Load under SUBFLOWS filter, got %+v ok=%v", sf, ok)
	}
	if nf, ok := iov.AdvanceField(); !ok || nf.Label != "Input" || nf.Value != "ConfigPath" {
		t.Fatalf("expected AdvanceField -> Input ConfigPath, got %+v ok=%v", nf, ok)
	}
	if nf, ok := iov.AdvanceField(); !ok || nf.Label != "Output" || nf.Value != "Cfg" {
		t.Fatalf("expected AdvanceField -> Output Cfg, got %+v ok=%v", nf, ok)
	}
	iov.SetFilter(IOFilterInputs)
	iov.SetSearch("OutOk")
	if _, ok := iov.SelectedItem(); ok {
		t.Fatal("expected no match for OutOk while filtered to INPUTS")
	}
	iov.SetFilter(IOFilterAll)
	if it, ok := iov.SelectedItem(); !ok || it.Name != "OutOk" {
		t.Fatalf("expected OutOk match under ALL filter, got %+v ok=%v", it, ok)
	}
}

var ansiSeq = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string { return ansiSeq.ReplaceAllString(s, "") }

func TestCheckViewShowsFullHintsAtAnyWidth(t *testing.T) {
	diag := func(rule, suggestion string) robin.Diagnostic {
		return robin.Diagnostic{
			Layer:      robin.LayerRefs,
			Severity:   robin.SeverityError,
			Line:       42,
			Rule:       rule,
			Message:    "control reference was not found in controlRepo.appmask for this flow",
			Suggestion: suggestion,
		}
	}
	long := "appmask['Window_SAP_Easy_Access_With_A_Very_Long_Unbroken_Name']['Button_Aceptar_Pedido'], appmask['Window SAP']['Button Cancelar'] END"
	report := &service.CheckReport{Flows: []service.CheckFlowReport{{
		FlowName: "Orders",
		Units: []service.CheckUnitReport{{
			Name:        "Main",
			ErrorCount:  3,
			Diagnostics: []robin.Diagnostic{diag("first", long+"1"), diag("second", long+"2"), diag("third", long+"3")},
		}},
	}}}
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }

	for _, density := range []string{"compact", "normal", "comfortable"} {
		st := theme.Build("muted-slate", density)
		for _, size := range [][2]int{{200, 40}, {100, 24}, {60, 12}, {40, 9}} {
			w, h := size[0], size[1]
			cv := NewCheckView()
			cv.SetReport(report)

			// Walk down with j, collecting every line the right pane ever shows.
			seen := ""
			rightW := max(20, w-max(26, (w*42)/100)-1)
			for range 80 {
				pane := cv.renderRight(rightW, h, true, st)
				if got := lipgloss.Height(lipgloss.NewStyle().Width(rightW).Render(pane)); got > h {
					t.Fatalf("%s %dx%d: pane height %d exceeds %d:\n%s", density, w, h, got, h, pane)
				}
				for ln := range strings.SplitSeq(stripANSI(pane), "\n") {
					if !strings.HasSuffix(seen, squash(ln)) {
						seen += squash(ln)
					}
				}
				cv.Move(1, FocusRight)
			}
			if cv.diagCursor != 2 {
				t.Fatalf("%s %dx%d: cursor = %d, want last diagnostic", density, w, h, cv.diagCursor)
			}
			for _, end := range []string{"END1", "END2", "END3"} {
				if !strings.Contains(seen, end) {
					t.Fatalf("%s %dx%d: hint ending in %s never fully visible:\n%s", density, w, h, end, seen)
				}
			}
			for range 80 {
				cv.renderRight(rightW, h, true, st)
				cv.Move(-1, FocusRight)
			}
			if cv.diagCursor != 0 || cv.diagScroll != 0 {
				t.Fatalf("%s %dx%d: expected to return to top, cursor=%d scroll=%d", density, w, h, cv.diagCursor, cv.diagScroll)
			}
		}
	}

	// On a common terminal the selected hint is complete without scrolling.
	st := theme.Build("muted-slate", "normal")
	cv := NewCheckView()
	cv.SetReport(report)
	if got := squash(stripANSI(cv.renderRight(57, 24, true, st))); !strings.Contains(got, squash("hint: "+long+"1")) {
		t.Fatalf("hint is cut at width 57:\n%s", got)
	}
}

func testStepFlow(t *testing.T) (*service.StatusReport, *service.FlowIOReport) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "subflows"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for rel, code := range map[string]string{
		"Main.robin":           "CALL Load\n",
		"subflows/Load.robin":  strings.Repeat("SET A TO 1\n", 60) + "SET Last TO 1\n",
		"subflows/Close.robin": "SET C TO 1\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(code), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	status := &service.StatusReport{Flows: []service.FlowStatus{{
		FlowName: "Orders",
		Dir:      dir,
		Units: []service.UnitStatus{
			{Name: "Main", RelPath: "Main.robin", State: service.StateModified},
			{Name: "Close", RelPath: "subflows/Close.robin", State: service.StateSynced},
			{Name: "Load", RelPath: "subflows/Load.robin", State: service.StateNew},
		},
	}}}
	ioRep := &service.FlowIOReport{Flows: []service.FlowIOContract{{
		FlowName:    "Orders",
		Description: "Processes orders",
		Inputs: []service.IOVariable{
			{Name: "InDone", ExternalName: "InDone", DataType: "Text", State: service.StateSynced},
			{Name: "InPath", ExternalName: "InPath", DataType: "Text", DefaultValue: "cfg.json", Description: "Config path", State: service.StateNew},
		},
		Subflows: []service.IOSubflow{
			{Name: "Close", File: "subflows/Close.robin", State: service.StateSynced},
			{Name: "Load", InputParams: []string{"Path"}, State: service.StateNew},
		},
	}}}
	return status, ioRep
}

func TestFlowsViewShowsOrderedSteps(t *testing.T) {
	st := theme.Build("muted-slate", "normal")
	status, ioRep := testStepFlow(t)
	fv := NewFlowsView()
	fv.SetData(status, nil, ioRep)

	// Opens on the first pending step, not on the first row.
	if s, ok := fv.SelectedStep(); !ok || s.Name != "InPath" {
		t.Fatalf("expected first pending step InPath, got %+v ok=%v", s, ok)
	}
	if _, ok := fv.Selected(); ok {
		t.Fatal("a variable has no Robin unit to clip")
	}
	got := stripANSI(fv.View(100, 24, FocusLeft, st))
	last := -1
	for _, want := range []string{"Orders · 3 pending", "1. VARIABLES", "2. SUBFLOWS", "3. MAIN"} {
		i := strings.Index(got, want)
		if i <= last {
			t.Fatalf("expected %q in order in:\n%s", want, got)
		}
		last = i
	}
	for _, want := range []string{"In PAD: Variables", "cfg.json", "Config path"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in:\n%s", want, got)
		}
	}

	// The position survives refreshes even when rows are added above it.
	fv.Move(2, FocusLeft)
	fv.Move(1, FocusRight)
	ioRep.Flows[0].Inputs = append(ioRep.Flows[0].Inputs, service.IOVariable{Name: "InExtra", State: service.StateNew})
	fv.SetData(status, nil, ioRep)
	if s, _ := fv.SelectedStep(); s.Name != "Load" || s.Fields[fv.fieldCursor].Label != "Input" {
		t.Fatalf("expected to stay on Load/Input, got %s field %d", s.Name, fv.fieldCursor)
	}

	fv.BackToFlows()
	if got := stripANSI(fv.View(100, 24, FocusLeft, st)); !strings.Contains(got, "4 pending") || !strings.Contains(got, "Processes orders") {
		t.Fatalf("unexpected project list:\n%s", got)
	}
}

func TestFlowsViewScrollsCodeAndFitsAnySize(t *testing.T) {
	status, ioRep := testStepFlow(t)
	for _, density := range []string{"compact", "normal", "comfortable"} {
		st := theme.Build("muted-slate", density)
		for _, size := range [][2]int{{160, 40}, {80, 20}, {40, 9}} {
			w, h := size[0], size[1]
			fv := NewFlowsView()
			fv.SetData(status, nil, ioRep)
			fv.SetSearch("load")
			leftW := max(26, (w*42)/100)
			rightW := max(20, w-leftW-1)
			seenEnd := false
			for range 80 {
				for name, pane := range map[string][2]any{
					"left":  {fv.renderLeft(leftW, h, true, st), leftW},
					"right": {fv.renderRight(rightW, h, true, st), rightW},
				} {
					text, paneW := pane[0].(string), pane[1].(int)
					if got := lipgloss.Height(lipgloss.NewStyle().Width(paneW).Render(text)); got > h {
						t.Fatalf("%s %dx%d: %s pane height %d exceeds %d:\n%s", density, w, h, name, got, h, stripANSI(text))
					}
					seenEnd = seenEnd || strings.Contains(stripANSI(text), "SET Last") || strings.Contains(stripANSI(text), "61 │")
				}
				fv.Move(1, FocusRight)
			}
			if !seenEnd {
				t.Fatalf("%s %dx%d: end of code never visible", density, w, h)
			}
			for range 80 {
				fv.renderRight(rightW, h, true, st)
				fv.Move(-1, FocusRight)
			}
			if fv.fieldCursor != 0 || fv.codeScroll != 0 {
				t.Fatalf("%s %dx%d: expected to return to top, field=%d scroll=%d", density, w, h, fv.fieldCursor, fv.codeScroll)
			}
		}
	}
}

func TestFlowsViewAdvanceWalksPendingSteps(t *testing.T) {
	status, ioRep := testStepFlow(t)
	fv := NewFlowsView()
	fv.SetData(status, nil, ioRep)

	var visited []string
	hint := ""
	for range 20 {
		s, _ := fv.SelectedStep()
		f, i, _ := fv.SelectedField()
		visited = append(visited, s.Name+"/"+f.Label)
		if hint = fv.Advance(s, i); strings.HasPrefix(hint, "all copied") {
			break
		}
	}
	want := []string{
		"InPath/Name", "InPath/External Name", "InPath/Default Value", "InPath/Description",
		"Load/Name", "Load/Input", "Load/Code",
		"Main/Code",
	}
	if !slices.Equal(visited, want) {
		t.Fatalf("visited %v, want %v", visited, want)
	}
	st := theme.Build("muted-slate", "normal")
	if got := stripANSI(fv.View(100, 24, FocusLeft, st)); !strings.Contains(got, "3 to confirm (e)") {
		t.Fatalf("expected copied steps awaiting confirmation:\n%s", got)
	}

	// Editing the code after copying makes the step pending again.
	main := filepath.Join(status.Flows[0].Dir, "Main.robin")
	if err := os.WriteFile(main, []byte("CALL Load\nCALL Close\n"), 0o644); err != nil {
		t.Fatalf("edit Main: %v", err)
	}
	fv.SetData(status, nil, ioRep)
	if got := stripANSI(fv.View(100, 24, FocusLeft, st)); !strings.Contains(got, "1 pending") || !strings.Contains(got, "CALL Close") {
		t.Fatalf("expected edited Main to be pending with a fresh preview:\n%s", got)
	}

	// A late copy result must not move the cursor once the user went elsewhere.
	s, _ := fv.SelectedStep()
	fv.GoTop(0)
	fv.Advance(s, 0)
	if cur, _ := fv.SelectedStep(); cur.Name != "InDone" {
		t.Fatalf("cursor moved to %s", cur.Name)
	}
}

func TestFlowsViewPendingFilterHidesFinishedWork(t *testing.T) {
	status, ioRep := testStepFlow(t)
	status.Flows = append(status.Flows, service.FlowStatus{
		FlowName: "Done",
		Units:    []service.UnitStatus{{Name: "Main", RelPath: "Main.robin", State: service.StateSynced}},
	})
	fv := NewFlowsView()
	fv.SetData(status, nil, ioRep)
	fv.SetFilter(FilterPending)
	if fv.RowCount() != 1 {
		t.Fatalf("expected only the project with pending work, got %d", fv.RowCount())
	}
	fv.EnterFlow()
	if got := stepNames(fv.filtered); !slices.Equal(got, []string{"InPath", "Load", "Main"}) {
		t.Fatalf("pending steps = %v", got)
	}
	fv.SetFilter(FilterAll)
	if fv.RowCount() != 5 {
		t.Fatalf("expected all 5 steps, got %d", fv.RowCount())
	}
}
