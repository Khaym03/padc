package robin_test

import (
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
)

func TestCheckUnitSiblingSelectorSuggestion(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	// LaunchExistingDbInAutomationMode has sibling LaunchExistingDbInUserControlMode.
	// Use a sibling-only parameter or verify unknown-argument runs cleanly against a real action.
	act, ok := idx.Get("Excel.LaunchExcel.Launch")
	if !ok {
		t.Fatal("Excel.LaunchExcel.Launch not found in embedded KB")
	}
	// Find a sibling with an input param not present on Excel.LaunchExcel.Launch.
	targetArg := ""
	wantSibling := ""
	baseParams := make(map[string]bool)
	for _, p := range act.InputParams {
		baseParams[strings.ToLower(p.Name)] = true
	}
	for _, sibID := range act.SiblingSelectors {
		sib, ok := idx.Get(sibID)
		if !ok {
			continue
		}
		for _, p := range sib.InputParams {
			if !baseParams[strings.ToLower(p.Name)] {
				targetArg = p.Name
				wantSibling = sib.ActionID
				break
			}
		}
		if targetArg != "" {
			break
		}
	}
	if targetArg == "" {
		t.Fatal("could not locate sibling-only param for test")
	}

	script := "Excel.LaunchExcel.Launch " + targetArg + ": $'''C:\\test.xlsx''' Instance=> ExcelInstance\n"
	res := robin.CheckUnit(script, idx, robin.CheckOptions{Unit: "Main"})
	found := false
	for _, d := range res.Diagnostics {
		if d.Layer == robin.LayerKB && d.Rule == "unknown-argument" && strings.Contains(d.Suggestion, wantSibling) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unknown-argument suggesting sibling %q, got diagnostics: %+v", wantSibling, res.Diagnostics)
	}
}

func TestCheckUnitCloudConnectorAndSubflowExit(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	cloudScript := `@@connectionDisplayName: 'bot@example.com'
External.InvokeCloudConnector Connection: 'conn-1' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365' OperationId: 'SendEmailV2' @'parameters/To': $'''a@b.com'''
EXIT FUNCTION
`
	resSub := robin.CheckUnit(cloudScript, idx, robin.CheckOptions{
		IsSubflow:            true,
		AllowCloudConnectors: true,
	})
	if resSub.ErrorCount != 0 {
		t.Fatalf("expected 0 errors in subflow with AllowCloudConnectors, got: %+v", resSub.Diagnostics)
	}

	resMain := robin.CheckUnit("EXIT FUNCTION\n", idx, robin.CheckOptions{IsSubflow: false})
	if resMain.ErrorCount == 0 {
		t.Fatal("expected error for EXIT FUNCTION in Main")
	}
}

func TestCheckUnitStackedCloudAnnotationsAndOnError(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	script := `@@dataset: '%Cfg[\'sharepoint\'][\'site_url\']%'
@@folderPath: '%Cfg[\'sharepoint\'][\'reportes_folder\']%'
@@connectionDisplayName: 'SharePoint Bot'
External.InvokeCloudConnector Connection: '6967dc49-9fd5-4bd4-bf8b-0e67c67f73bf' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_sharepointonline' OperationId: 'CreateFile' @dataset: Cfg['sharepoint']['site_url'] @folderPath: Cfg['sharepoint']['reportes_folder'] @name: SummarySpFileName @body: SummaryBin @CreateFileResponse=> CreatedSumFile
ON ERROR REPEAT 2 TIMES WAIT 5
END
`
	res := robin.CheckUnit(script, idx, robin.CheckOptions{
		IsSubflow:            true,
		AllowCloudConnectors: true,
	})
	if res.ErrorCount != 0 {
		t.Fatalf("expected 0 errors for stacked cloud annotations + ON ERROR, got: %+v", res.Diagnostics)
	}
}

func TestCheckRefsAndAutoConnection(t *testing.T) {
	refs := robin.RefCatalog{
		ControlRepoJSON: `{"Version":1,"Screens":[{"Name":"Login","Controls":[{"Name":"SubmitBtn"}]}]}`,
		ImageRepoJSON:   `{"Version":1,"Images":[{"Name":"Logo"}],"Folders":[]}`,
		Connections: []robin.KnownConnection{
			{InternalID: "guid-o365", ConnectorID: "/providers/Microsoft.PowerApps/apis/shared_office365", DisplayName: "Outlook"},
		},
	}

	valid := `UIAutomation.Click.Click Element: appmask['Login']['SubmitBtn']
MouseAndKeyboard.MoveMouseToImage.MoveToImage Image: imgrepo['Logo']
External.InvokeCloudConnector Connection: 'AUTO' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365'
`
	if diags := robin.CheckRefs(valid, refs, "Main.robin", "Main"); len(diags) != 0 {
		t.Fatalf("expected 0 ref errors, got: %+v", diags)
	}

	broken := `UIAutomation.Click.Click Element: appmask['Login']['SubmitBtm']
MouseAndKeyboard.MoveMouseToImage.MoveToImage Image: imgrepo['Logos']
External.InvokeCloudConnector Connection: 'missing' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365'
`
	diags := robin.CheckRefs(broken, refs, "Main.robin", "Main")
	if len(diags) != 3 {
		t.Fatalf("expected 3 ref errors, got %d: %+v", len(diags), diags)
	}
	if !strings.Contains(diags[0].Suggestion, "SubmitBtn") {
		t.Fatalf("expected fuzzy control suggestion SubmitBtn, got: %+v", diags[0])
	}
	if !strings.Contains(diags[1].Suggestion, "Logo") {
		t.Fatalf("expected fuzzy image suggestion Logo, got: %+v", diags[1])
	}
	if !strings.Contains(diags[2].Suggestion, "guid-o365") {
		t.Fatalf("expected connection suggestion guid-o365, got: %+v", diags[2])
	}
}
