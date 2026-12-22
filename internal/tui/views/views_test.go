package views

import (
	"strings"
	"testing"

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
}
