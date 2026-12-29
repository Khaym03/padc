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

func TestCheckUnitUnsupportedUnaryNot(t *testing.T) {
	positives := []struct {
		name string
		code string
	}{
		{
			name: "if not function call",
			code: "IF NOT StartsWith(Path, $'''/''', False) THEN\nSET A TO 1\nEND\n",
		},
		{
			name: "if nested not paren",
			code: "IF (A = 1 AND NOT (B = True AND C = True)) THEN\nSET X TO 1\nEND\n",
		},
		{
			name: "set to not var",
			code: "SET SendEmails TO NOT SkipBool\n",
		},
		{
			name: "else if not",
			code: "IF A = 1 THEN\nSET X TO 1\nELSE IF NOT Done THEN\nSET X TO 2\nEND\n",
		},
		{
			name: "loop while not",
			code: "LOOP WHILE NOT Done\nSET Done TO True\nEND\n",
		},
	}

	for _, tc := range positives {
		t.Run(tc.name, func(t *testing.T) {
			res := robin.CheckUnit(tc.code, nil, robin.CheckOptions{
				Unit:      "Main",
				KnownVars: []string{"Path", "A", "B", "C", "SkipBool", "Done"},
			})
			var matched *robin.Diagnostic
			for i := range res.Diagnostics {
				d := &res.Diagnostics[i]
				if d.Rule == "unsupported-unary-not" {
					matched = d
					break
				}
			}
			if matched == nil {
				t.Fatalf("expected unsupported-unary-not diagnostic, got: %+v", res.Diagnostics)
			}
			if matched.Layer != robin.LayerSyntax || matched.Severity != robin.SeverityError {
				t.Errorf("unexpected layer/severity: %+v", matched)
			}
			if matched.Suggestion == "" {
				t.Errorf("expected non-empty suggestion: %+v", matched)
			}
		})
	}

	negatives := []struct {
		name string
		code string
	}{
		{
			name: "triple-quoted literal containing NOT",
			code: "SET Msg TO $'''NOT found'''\n",
		},
		{
			name: "single-quoted literal containing NOT",
			code: "SET Obj TO { 'k': 'NOT found' }\n",
		},
		{
			name: "identifier with Not prefix",
			code: "SET NotifyFlag TO True\n",
		},
		{
			name: "explicit boolean comparison",
			code: "IF (A = False OR B = False) THEN\nSET X TO 1\nEND\n",
		},
	}

	for _, tc := range negatives {
		t.Run(tc.name, func(t *testing.T) {
			res := robin.CheckUnit(tc.code, nil, robin.CheckOptions{
				Unit:      "Main",
				KnownVars: []string{"A", "B"},
			})
			for _, d := range res.Diagnostics {
				if d.Rule == "unsupported-unary-not" {
					t.Fatalf("did NOT expect unsupported-unary-not, got: %+v", d)
				}
			}
		})
	}
}

func TestCheckUnitExternalRunFlow(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	script := `@@flowname: 'Retenciones_v2'
External.RunFlow FlowId: 'ac98b9f1-fae7-4db8-8623-0c7d16994fa2' WaitToComplete: True @EmailTo: Email_Ret_To @EmailCC: Email_Ret_Cc @retencionesDir: Ruta_Anio_Destino @Result=> FlowOut
ON ERROR
    SET ErrFlag TO True
END
`
	for _, allowCloud := range []bool{false, true} {
		res := robin.CheckUnit(script, idx, robin.CheckOptions{
			Unit:                 "Main",
			KnownVars:            []string{"Email_Ret_To", "Email_Ret_Cc", "Ruta_Anio_Destino"},
			AllowCloudConnectors: allowCloud,
		})
		if res.ErrorCount != 0 {
			t.Fatalf("AllowCloudConnectors=%v: expected 0 errors for External.RunFlow, got: %+v", allowCloud, res.Diagnostics)
		}
	}

	missingVarScript := `@@flowname: 'Retenciones_v2'
External.RunFlow FlowId: 'ac98b9f1-fae7-4db8-8623-0c7d16994fa2' WaitToComplete: True @EmailTo: MissingVar
`
	resMissing := robin.CheckUnit(missingVarScript, idx, robin.CheckOptions{
		Unit: "Main",
	})
	foundUndefined := false
	for _, d := range resMissing.Diagnostics {
		if d.Rule == "undefined-variable" && strings.Contains(d.Message, "MissingVar") {
			foundUndefined = true
			break
		}
	}
	if !foundUndefined {
		t.Fatalf("expected undefined-variable for MissingVar, got: %+v", resMissing.Diagnostics)
	}
}

func TestCheckUnitEscapedQuoteBeforeClosingQuote(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	script := "WebAutomation.GetDetailsOfElement BrowserInstance: Browser Control: appmask['Web Page \\'h ... AAAAAIcQJw\\'']['Nro_doc_seq'] AttributeName: $'''Own Text''' AttributeValue=> Secuencial_Inicial\n"
	res := robin.CheckUnit(script, idx, robin.CheckOptions{
		Unit:      "IR_A_Obtener_sequencial",
		KnownVars: []string{"Browser"},
	})
	if res.ErrorCount != 0 {
		t.Fatalf("expected 0 errors for escaped quote before closing quote, got: %+v", res.Diagnostics)
	}

	vars := robin.ExtractFlowVars(script, idx)
	foundOut := false
	for _, v := range vars {
		if strings.EqualFold(v, "Secuencial_Inicial") {
			foundOut = true
			break
		}
	}
	if !foundOut {
		t.Fatalf("expected Secuencial_Inicial to be extracted as defined var, got: %v", vars)
	}

	// Direct ParseAction checks for \'], \\'], and '' doubled quotes.
	cases := []struct {
		name     string
		stmt     string
		wantArgs int
		wantOut  string
		wantVar  string
	}{
		{
			name:     "escaped quote before closing quote",
			stmt:     `WebAutomation.GetDetailsOfElement BrowserInstance: Browser Control: appmask['Web Page \'x\'']['Nro_doc_seq'] AttributeName: "" AttributeValue=> Secuencial_Inicial`,
			wantArgs: 3,
			wantOut:  "AttributeValue",
			wantVar:  "Secuencial_Inicial",
		},
		{
			name:     "escaped backslash before closing quote",
			stmt:     `WebAutomation.GetDetailsOfElement BrowserInstance: Browser Control: appmask['Web Page \\']['Nro_doc_seq'] AttributeName: "" AttributeValue=> OutVal`,
			wantArgs: 3,
			wantOut:  "AttributeValue",
			wantVar:  "OutVal",
		},
		{
			name:     "doubled quote inside single-quoted literal",
			stmt:     `WebAutomation.GetDetailsOfElement BrowserInstance: Browser Control: appmask['It''s a page']['Nro_doc_seq'] AttributeName: "" AttributeValue=> OutVal`,
			wantArgs: 3,
			wantOut:  "AttributeValue",
			wantVar:  "OutVal",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pa := robin.ParseAction(tc.stmt)
			if len(pa.Args) != tc.wantArgs {
				t.Fatalf("expected %d args, got %d: %+v", tc.wantArgs, len(pa.Args), pa.Args)
			}
			if len(pa.Outputs) != 1 || pa.Outputs[0].Name != tc.wantOut || pa.Outputs[0].Var != tc.wantVar {
				t.Fatalf("expected output %s=>%s, got: %+v", tc.wantOut, tc.wantVar, pa.Outputs)
			}
		})
	}
}
