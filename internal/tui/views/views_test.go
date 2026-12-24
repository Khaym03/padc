package views

import (
	"regexp"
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
	fv.SetData(status, check)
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
	if mod, ok := fv.NextModified(); !ok || mod.UnitName != "Worker" {
		t.Fatalf("expected NextModified -> Worker, got %+v ok=%v", mod, ok)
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
	fvMulti.SetData(multiStatus, nil)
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
