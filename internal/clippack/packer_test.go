package clippack

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/robin"
)

const sampleControlRepo = `{
  "Screens": [
    {
      "Name": "Web Page 'h ... nUpCheck=1'",
      "ElementTypeName": "WebPage",
      "InstanceId": "screen-guid-1",
      "ScreenShot": "BASE64_SCREEN_SHOT",
      "ExtraUndocumentedField": 42,
      "Controls": [
        {
          "Name": "Span 'Ventas'",
          "InstanceId": "ctrl-guid-ventas",
          "ScreenShot": "BASE64_VENTAS",
          "Selectors": [{"Name": "Default", "IsCustom": true, "CustomSelector": "> span[Text=\"Ventas\"]"}]
        },
        {
          "Name": "Span 'Unused'",
          "InstanceId": "ctrl-guid-unused",
          "ScreenShot": "BASE64_UNUSED",
          "Selectors": []
        }
      ]
    },
    {
      "Name": "Unused Window",
      "InstanceId": "screen-guid-unused",
      "Controls": []
    }
  ],
  "Version": 1
}`

const sampleImageRepo = `{
  "Folders": [],
  "Images": [
    {"Id": "img-1", "Name": "Boton Publicar", "Screenshot": "BASE64_IMG1"},
    {"Id": "img-2", "Name": "Unused Img", "Screenshot": "BASE64_IMG2"}
  ],
  "Version": 1
}`

func TestPackUnitPrunesLosslesslyAndEmitsValidFooter(t *testing.T) {
	code := strings.Join([]string{
		`WebAutomation.Click.Click BrowserInstance: Browser Control: appmask['Web Page \'h ... nUpCheck=1\'']['Span \'Ventas\'']`,
		`MouseAndKeyboard.MoveMouseToImage.ClickImage Image: imgrepo['Boton Publicar']`,
	}, "\n")

	assets := FlowAssets{
		ControlRepoJSON: sampleControlRepo,
		ImageRepoJSON:   sampleImageRepo,
		ImportMeta:      robin.DefaultImportMetadata(),
	}

	res, err := PackUnit(code, assets, Options{StripScreenshots: true})
	if err != nil {
		t.Fatalf("PackUnit failed: %v", err)
	}
	if res.HasBlockingErrors(false) {
		t.Fatalf("unexpected blocking errors: lint=%+v missingCtrl=%+v missingImg=%+v", res.LintIssues, res.MissingControls, res.MissingImages)
	}
	if res.ScreensIncluded != 1 || res.ControlsIncluded != 1 || res.ImagesIncluded != 1 {
		t.Fatalf("unexpected pruned counts: %+v", res)
	}

	// Verify exact footer header with blank line and CRLF line endings.
	if !strings.Contains(res.Payload, "\r\n# [ControlRepository][PowerAutomateDesktop]\r\n\r\n{") {
		t.Fatalf("missing exact CRLF ControlRepository header + blank line in payload:\n%s", res.Payload)
	}

	_, footerPart, ok := strings.Cut(res.Payload, "# [ControlRepository][PowerAutomateDesktop]\r\n\r\n")
	if !ok {
		t.Fatal("failed to locate footer JSON")
	}

	var footer clipboardFooter
	if err := json.Unmarshal([]byte(footerPart), &footer); err != nil {
		t.Fatalf("footer JSON is invalid: %v\n%s", err, footerPart)
	}
	if len(footer.ControlRepositorySymbols) != 1 || footer.ControlRepositorySymbols[0].Name != "appmask" {
		t.Fatalf("unexpected ControlRepositorySymbols: %+v", footer.ControlRepositorySymbols)
	}

	repoStr := footer.ControlRepositorySymbols[0].Repository
	if !strings.Contains(repoStr, "ctrl-guid-ventas") || !strings.Contains(repoStr, "ExtraUndocumentedField") {
		t.Fatalf("expected lossless preservation of InstanceId and undocumented fields, got:\n%s", repoStr)
	}
	if strings.Contains(repoStr, "ctrl-guid-unused") || strings.Contains(repoStr, "Unused Window") {
		t.Fatalf("unused controls/screens were not pruned:\n%s", repoStr)
	}
	if strings.Contains(repoStr, "BASE64_VENTAS") || strings.Contains(repoStr, "BASE64_SCREEN_SHOT") {
		t.Fatalf("expected screenshots to be stripped when StripScreenshots=true:\n%s", repoStr)
	}

	imgStr := footer.ImageRepositorySymbol.Repository
	if !strings.Contains(imgStr, "Boton Publicar") || strings.Contains(imgStr, "Unused Img") {
		t.Fatalf("unexpected pruned imageRepo:\n%s", imgStr)
	}
}

func TestPackUnitCatchesMissingControlAndSuggestsClosest(t *testing.T) {
	code := `WebAutomation.Click.Click BrowserInstance: Browser Control: appmask['Web Page \'h ... nUpCheck=1\'']['Span \'Venta\'']`
	assets := FlowAssets{
		ControlRepoJSON: sampleControlRepo,
		ImportMeta:      robin.DefaultImportMetadata(),
	}

	res, err := PackUnit(code, assets, Options{})
	if err != nil {
		t.Fatalf("PackUnit returned unexpected error: %v", err)
	}
	if !res.HasBlockingErrors(false) || len(res.MissingControls) != 1 {
		t.Fatalf("expected 1 missing control error, got: %+v", res.MissingControls)
	}
	mc := res.MissingControls[0]
	if len(mc.Suggestions) == 0 || !strings.Contains(mc.Suggestions[0], "Span 'Ventas'") {
		t.Fatalf("expected suggestion for Span 'Ventas', got: %+v", mc.Suggestions)
	}
}

func TestPackUnitStripsSensitiveAndIncludesMatchingConnectionReferences(t *testing.T) {
	code := strings.Join([]string{
		"@SENSITIVE: []",
		"SET IsMailSent TO True",
		"@@connectionDisplayName: 'Office 365 Outlook'",
		"External.InvokeCloudConnector Connection: '3502650b-950a-4ee9-93f9-4e0fc926f9e6' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365' OperationId: 'SendEmailV2'",
	}, "\n")

	assets := FlowAssets{
		ImportMeta: robin.DefaultImportMetadata(),
		ConnectionReferences: []ConnectionRef{
			{
				ConnectorID:           "/providers/Microsoft.PowerApps/apis/shared_office365",
				DisplayName:           "Office 365 Outlook",
				InternalID:            "3502650b-950a-4ee9-93f9-4e0fc926f9e6",
				LogicalName:           "astrocol_sharedoffice365_6a491",
				ConnectionName:        "shared-office365-1234",
				ConnectionDisplayName: "user@example.com",
			},
			{
				ConnectorID:    "/providers/Microsoft.PowerApps/apis/shared_sharepointonline",
				InternalID:     "unused-guid",
				LogicalName:    "unused_sp",
				ConnectionName: "shared-sp-9999",
			},
		},
	}

	res, err := PackUnit(code, assets, Options{})
	if err != nil {
		t.Fatalf("PackUnit failed: %v", err)
	}
	if res.HasBlockingErrors(false) {
		t.Fatalf("unexpected errors: %+v", res)
	}
	if strings.Contains(res.Payload, "@SENSITIVE:") {
		t.Fatalf("@SENSITIVE was not stripped from clipboard payload:\n%s", res.Payload)
	}
	if res.ConnectionsIncluded != 1 {
		t.Fatalf("expected 1 filtered ConnectionReference, got %d", res.ConnectionsIncluded)
	}

	parsed, err := ParseClipboardFooter(res.Payload)
	if err != nil {
		t.Fatalf("ParseClipboardFooter round-trip failed: %v", err)
	}
	if len(parsed.ConnectionReferences) != 1 || parsed.ConnectionReferences[0].InternalID != "3502650b-950a-4ee9-93f9-4e0fc926f9e6" {
		t.Fatalf("unexpected round-tripped ConnectionReferences: %+v", parsed.ConnectionReferences)
	}

	// Verify missing ConnectionReference is detected when assets lack it.
	resMissing, err := PackUnit(code, FlowAssets{ImportMeta: robin.DefaultImportMetadata()}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !resMissing.HasBlockingErrors(false) || len(resMissing.MissingConnections) != 1 {
		t.Fatalf("expected 1 MissingConnection error, got: %+v", resMissing.MissingConnections)
	}
}

func TestPackUnitAutoResolvesPlaceholderConnection(t *testing.T) {
	code := strings.Join([]string{
		"@@connectionDisplayName: 'Old Placeholder'",
		"External.InvokeCloudConnector Connection: 'AUTO' ConnectorId: '/providers/Microsoft.PowerApps/apis/shared_office365' OperationId: 'SendEmailV2'",
	}, "\n")

	assets := FlowAssets{
		ImportMeta: robin.DefaultImportMetadata(),
		ConnectionReferences: []ConnectionRef{
			{
				ConnectorID:           "/providers/Microsoft.PowerApps/apis/shared_office365",
				DisplayName:           "Office 365 Prod",
				InternalID:            "real-guid-1234",
				LogicalName:           "org_office365",
				ConnectionName:        "shared-office365-real",
				ConnectionDisplayName: "bot@org.com",
			},
		},
	}

	res, err := PackUnit(code, assets, Options{AutoResolveConnections: true})
	if err != nil {
		t.Fatalf("PackUnit failed: %v", err)
	}
	if res.HasBlockingErrors(false) {
		t.Fatalf("unexpected errors after auto-resolve: %+v", res)
	}
	if res.ConnectionsResolved != 1 || res.ConnectionsIncluded != 1 {
		t.Fatalf("expected 1 resolved and 1 included connection, got resolved=%d included=%d", res.ConnectionsResolved, res.ConnectionsIncluded)
	}
	if !strings.Contains(res.Payload, "Connection: 'real-guid-1234'") {
		t.Fatalf("expected Connection ID to be rewritten in payload:\n%s", res.Payload)
	}
	if !strings.Contains(res.Payload, "@@connectionDisplayName: 'Office 365 Prod'") {
		t.Fatalf("expected @@connectionDisplayName to be updated in payload:\n%s", res.Payload)
	}
}

func TestPackResultIssueSummary(t *testing.T) {
	lintErr := robin.LintIssue{Severity: robin.SeverityError, Line: 1, Message: "bad"}
	lintWarn := robin.LintIssue{Severity: robin.SeverityWarning, Line: 2, Message: "meh"}
	ref := MissingRef{Line: 3, Reference: "x"}

	for _, tc := range []struct {
		name string
		res  PackResult
		want string
	}{
		{"clean", PackResult{}, ""},
		{"warnings only", PackResult{LintIssues: []robin.LintIssue{lintWarn}}, ""},
		{"one error", PackResult{LintIssues: []robin.LintIssue{lintErr, lintWarn}}, "1 error"},
		{"one missing ref", PackResult{MissingControls: []MissingRef{ref}}, "1 missing ref"},
		{
			"errors and all ref kinds",
			PackResult{
				LintIssues:         []robin.LintIssue{lintErr, lintErr},
				MissingControls:    []MissingRef{ref},
				MissingImages:      []MissingRef{ref},
				MissingConnections: []MissingRef{ref},
			},
			"2 errors, 3 missing refs",
		},
	} {
		if got := tc.res.IssueSummary(); got != tc.want {
			t.Errorf("%s: IssueSummary() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
