package robin

import (
	"strings"
	"testing"
)

func TestExtractControlAndImageRefs(t *testing.T) {
	code := strings.Join([]string{
		"# appmask['Commented']['ShouldIgnore']",
		`WebAutomation.Click.Click BrowserInstance: Browser Control: appmask['Web Page \'h ... 1\'']['Span \'Ventas\'']`,
		`UIAutomation.FocusWindow Window: appmask['SALIR DEL PEDIDO']`,
		`SET Text TO $'''not a real ref: appmask['Inside']['Triple']'''`,
		`MouseAndKeyboard.MoveMouseToImage.ClickImage Image: imgrepo['Boton Publicar']`,
		`MouseAndKeyboard.MoveMouseToImage.ClickImage Image: imgrepo['ERP']['SaveBtn']`,
	}, "\n")

	ctrlRefs := ExtractControlRefs(code)
	if len(ctrlRefs) != 2 {
		t.Fatalf("expected 2 control refs, got %d: %+v", len(ctrlRefs), ctrlRefs)
	}
	if ctrlRefs[0].Screen != "Web Page 'h ... 1'" || ctrlRefs[0].Control != "Span 'Ventas'" || ctrlRefs[0].Line != 2 {
		t.Fatalf("unexpected ctrlRef[0]: %+v", ctrlRefs[0])
	}
	if ctrlRefs[1].Screen != "SALIR DEL PEDIDO" || ctrlRefs[1].Control != "" || ctrlRefs[1].Line != 3 {
		t.Fatalf("unexpected ctrlRef[1]: %+v", ctrlRefs[1])
	}

	imgRefs := ExtractImageRefs(code)
	if len(imgRefs) != 2 {
		t.Fatalf("expected 2 image refs, got %d: %+v", len(imgRefs), imgRefs)
	}
	if len(imgRefs[0].Parts) != 1 || imgRefs[0].Parts[0] != "Boton Publicar" {
		t.Fatalf("unexpected imgRef[0]: %+v", imgRefs[0])
	}
	if len(imgRefs[1].Parts) != 2 || imgRefs[1].Parts[0] != "ERP" || imgRefs[1].Parts[1] != "SaveBtn" {
		t.Fatalf("unexpected imgRef[1]: %+v", imgRefs[1])
	}
}

func TestExtractConnectionUsages(t *testing.T) {
	code := strings.Join([]string{
		"@@'emailMessage/Sensitivity': ''",
		"@@connectionDisplayName: 'Office 365 Outlook'",
		"External.InvokeCloudConnector Connection: '3502650b-950a-4ee9-93f9-4e0fc926f9e6' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365' OperationId: 'SendEmailV2'",
	}, "\n")

	usages := ExtractConnectionUsages(code)
	if len(usages) != 1 {
		t.Fatalf("expected 1 connection usage, got %d", len(usages))
	}
	if usages[0].InternalID != "3502650b-950a-4ee9-93f9-4e0fc926f9e6" ||
		usages[0].ConnectorID != "/providers/Microsoft.PowerApps/apis/shared_office365" ||
		usages[0].DisplayName != "Office 365 Outlook" {
		t.Fatalf("unexpected connection usage: %+v", usages[0])
	}
}

func TestParseImportMetadataAndFlowDirective(t *testing.T) {
	script := strings.Join([]string{
		"@@ConnectionString: ''",
		"@@Type: 'Local'",
		"@@DesktopType: 'local'",
		"@@DisplayName: 'Local computer'",
		"@SENSITIVE: []",
		"# @flow: D365 - Pedidos - v2.0.0",
		"SET X TO 1",
	}, "\n")

	meta := ParseImportMetadata(script)
	if meta.DisplayName != "Local computer" || meta.Type != "Local" || meta.DesktopType != "local" {
		t.Fatalf("unexpected import metadata: %+v", meta)
	}
	if got := ExtractFlowNameDirective(script); got != "D365 - Pedidos - v2.0.0" {
		t.Fatalf("ExtractFlowNameDirective = %q, want %q", got, "D365 - Pedidos - v2.0.0")
	}
}

func TestLintUnitValidAndInvalidCases(t *testing.T) {
	valid := strings.Join([]string{
		"@@connectionDisplayName: 'Office365'",
		"@@folderPath: '/Shared Documents'",
		"Web.InvokeWebService Url: $'''https://example.com'''",
		"    ON ERROR REPEAT 2 TIMES WAIT 2",
		"    ON ERROR",
		"        SET Failed TO True",
		"    END",
		"IF Failed = False THEN",
		"    LOOP FOREACH Item IN List",
		"        SET X TO $'''multiline",
		"END",
		"IF fake'''",
		"    END",
		"END",
	}, "\n")

	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid Robin, got: %+v", issues)
	}

	broken := strings.Join([]string{
		"FUNCTION Accidental GLOBAL",
		"    IF X = 1 THEN",
		"        SET Y TO 2",
		"END FUNCTION",
	}, "\n")

	issues := LintUnit(broken)
	if len(issues) < 3 {
		t.Fatalf("expected at least 3 lint issues (FUNCTION, END FUNCTION, unclosed IF), got %d: %+v", len(issues), issues)
	}
}

func TestLintUnitRejectsInvalidOnErrorAttachmentAndBody(t *testing.T) {
	// Valid: WAIT (Module.Action...) FOR + ON ERROR, and BLOCK + ON BLOCK ERROR with SET/GOTO.
	valid := strings.Join([]string{
		"WAIT (WebAutomation.WaitForWebPageContent.WebPageToContainElement BrowserInstance: Browser) FOR 15",
		"    ON ERROR REPEAT 1 TIMES WAIT 2",
		"    ON ERROR",
		"        SET TimedOut TO True",
		"    END",
		"BLOCK",
		"ON BLOCK ERROR",
		"    SET Fallback TO $'''N/A'''",
		"END",
		"    SET Fallback TO $'''%Obj.opt%'''",
		"END",
	}, "\n")
	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid WAIT/BLOCK error handling, got: %+v", issues)
	}

	// Invalid: ON ERROR attached to SET, and module action Logging.LogMessage inside ON ERROR.
	invalid := strings.Join([]string{
		"SET LastErrorUrl TO $'''%Obj.url%'''",
		"ON ERROR",
		"    SET LastErrorUrl TO $'''N/A'''",
		"END",
		"External.InvokeCloudConnector Connection: 'abc' ConnectorId: '/x' OperationId: 'SendEmailV2'",
		"    ON ERROR REPEAT 2 TIMES WAIT 5",
		"    ON ERROR",
		"        Logging.LogMessage Message: $'''fail''' LogLevel: Logging.LogLevel.WarningLevel",
		"    END",
	}, "\n")
	issues := LintUnit(invalid)
	if len(issues) != 2 {
		t.Fatalf("expected 2 lint errors (SET+ON ERROR and Logging inside ON ERROR), got %d: %+v", len(issues), issues)
	}
	if !strings.Contains(issues[0].Message, "ON ERROR no puede adjuntarse") {
		t.Errorf("unexpected issue[0]: %+v", issues[0])
	}
	if !strings.Contains(issues[1].Message, "no permitida dentro de ON ERROR") {
		t.Errorf("unexpected issue[1]: %+v", issues[1])
	}
}

func TestLintUnitRejectsIndexedSetTargetsAndBadGetPathPartParam(t *testing.T) {
	valid := strings.Join([]string{
		"SET GLOBAL.SharedFlag TO True",
		"SET RunCtx TO { 'Preclaimed': True, 'BCEnv': $'''PROD''' }",
		"File.GetPathPart File: $'''C:\\a\\b.xlsx''' FileNameWithoutExtension=> BaseName",
		"SET Note TO $'''arrow inside string => Obj[\\'ok\\']'''",
	}, "\n")
	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid SET/GetPathPart, got: %+v", issues)
	}

	invalid := strings.Join([]string{
		"SET RunCtxOut['Preclaimed'] TO PreclaimBool",
		"SET RunCtxOut.BCEnv TO CleanEnv",
		"Text.Trim Text: Raw TrimOption: Text.TrimOption.Both TrimmedText=> RunCtxOut['BCEnv']",
		"File.GetPathPart File: $'''C:\\a\\b.xlsx''' FileNameNoExtension=> BaseName",
	}, "\n")
	issues := LintUnit(invalid)
	if len(issues) != 4 {
		t.Fatalf("expected 4 lint errors, got %d: %+v", len(issues), issues)
	}
	if !strings.Contains(issues[0].Message, "destino inválido en SET") {
		t.Errorf("unexpected issue[0]: %+v", issues[0])
	}
	if !strings.Contains(issues[1].Message, "destino inválido en SET") {
		t.Errorf("unexpected issue[1]: %+v", issues[1])
	}
	if !strings.Contains(issues[2].Message, "destino inválido en salida") {
		t.Errorf("unexpected issue[2]: %+v", issues[2])
	}
	if !strings.Contains(issues[3].Message, "FileNameWithoutExtension=>") {
		t.Errorf("unexpected issue[3]: %+v", issues[3])
	}
}

func TestLintUnitRejectsSharePointHttpRequestMistakes(t *testing.T) {
	valid := strings.Join([]string{
		"@@dataset: 'https://x'",
		"@@connectionDisplayName: 'SharePoint'",
		"External.InvokeCloudConnector Connection: 'abc' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_sharepointonline' OperationId: 'HttpRequest' @dataset: $'''https://x''' @'parameters/method': $'''GET''' @'parameters/uri': $'''_api/web''' @'parameters/headers': { 'Accept': $'''application/json''' } @HttpRequestResponse=> Resp",
	}, "\n")
	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid SharePoint HttpRequest, got: %+v", issues)
	}

	invalid := strings.Join([]string{
		"@@'parameters/method': 'GET'",
		"@@'parameters/uri': '%QueryUri%'",
		"External.InvokeCloudConnector Connection: 'abc' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_sharepointonline' OperationId: 'HttpRequest' @dataset: SiteUrl @'parameters/method': $'''GET''' @'parameters/uri': QueryUri @'parameters/headers': QueryHeaders @HttpRequestResponse=> Resp",
	}, "\n")
	issues := LintUnit(invalid)
	if len(issues) != 3 {
		t.Fatalf("expected 3 lint errors (2 bad @@ annotations, var headers), got %d: %+v", len(issues), issues)
	}
}

func TestLintUnitRejectsUnescapedSingleQuotesInTripleStrings(t *testing.T) {
	valid := strings.Join([]string{
		`SET Empty TO $'''%''%'''`,
		`SET Path TO $'''%Cfg['sharepoint']['site_url']%'''`,
		`SET Filter TO $'''https://bc/?filter=\'No.\' IS \'%CurrentOV.Num%\''''`,
		`SET UpdateUri TO $'''_api/web/lists/getbytitle(\'%LibName%\')/items(%ItemIdStr%)/validateUpdateListItem'''`,
	}, "\n")
	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for properly escaped single quotes, got: %+v", issues)
	}

	invalid := strings.Join([]string{
		`SET UpdateUri TO $'''_api/web/lists/getbytitle('%LibName%')/items(%ItemIdStr%)/validateUpdateListItem'''`,
		`SET QueryUri TO $'''$filter=%Col% eq 'PENDIENTE''''`,
	}, "\n")
	issues := LintUnit(invalid)
	if len(issues) != 2 {
		t.Fatalf("expected 2 lint errors for unescaped single quotes, got %d: %+v", len(issues), issues)
	}
	for i, iss := range issues {
		if !strings.Contains(iss.Message, "comilla simple") {
			t.Errorf("unexpected issue[%d]: %+v", i, iss)
		}
	}
}

func TestLintUnitRejectsUnescapedPercentInTripleStrings(t *testing.T) {
	valid := strings.Join([]string{
		`SET P1 TO $'''100%%'''`,
		`SET P2 TO $'''<table width=\"100%%\" cellpadding=\"9\"><tbody>%TableRowsHtml%</tbody></table>'''`,
		`SET P3 TO $'''%A%%B%'''`,
		`SET P4 TO $'''%Var%%%'''`,
		`SET P5 TO $'''%Var%%%20'''`,
		`SET P6 TO $'''%%=%%25| =%%20'''`,
		`SET P7 TO $'''%'100%'%'''`,
		`SET P8 TO $'''%Obj['a%b']%'''`,
		`SET P9 TO $'''100\%'''`,
		`SET P10 TO $'''%Count > 0%'''`,
		"SET P11 TO $'''<div>\n<table width=\\\"100%%\\\">%Row%</table>\n</div>'''",
	}, "\n")
	if issues := LintUnit(valid); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid percent usage, got: %+v", issues)
	}

	cases := []struct {
		name string
		code string
	}{
		{
			name: "SF_08b repro",
			code: `SET OrdersSectionHtml TO $'''<table width=\"100%\" cellpadding=\"9\"><tbody>%TableRowsHtml%</tbody></table>'''`,
		},
		{
			name: "single unclosed percent",
			code: `SET A TO $'''100%'''`,
		},
		{
			name: "even-count CSS percent",
			code: `SET A TO $'''width:100%;height:50%;'''`,
		},
		{
			name: "even-count URL percent",
			code: `SET A TO $'''a%20b%20c'''`,
		},
		{
			name: "multiline unescaped percent",
			code: "SET A TO $'''<div>\n<table width=\\\"100%\\\">\n%Row%\n</table>'''",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issues := LintUnit(tc.code)
			if len(issues) == 0 {
				t.Fatalf("expected lint error for %s, got 0", tc.name)
			}
			found := false
			for _, iss := range issues {
				if iss.Severity == SeverityError && strings.Contains(iss.Message, "%") {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected SeverityError mentioning '%%' for %s, got: %+v", tc.name, issues)
			}
		})
	}
}
