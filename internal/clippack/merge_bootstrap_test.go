package clippack

import (
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/robin"
)

func TestMergeControlAndImageRepoJSON(t *testing.T) {
	incoming := `{
  "Screens": [
    {
      "Name": "Web Page 'h ... nUpCheck=1'",
      "ElementTypeName": "WebPage",
      "InstanceId": "screen-guid-1",
      "Controls": [
        {
          "Name": "Button 'Guardar'",
          "InstanceId": "ctrl-guid-guardar",
          "Selectors": [{"Name": "Default", "IsCustom": true, "CustomSelector": "> button[Text=\"Guardar\"]"}]
        }
      ]
    },
    {
      "Name": "Popup Dialog",
      "InstanceId": "screen-guid-popup",
      "Controls": [
        {"Name": "BtnOK", "InstanceId": "ctrl-guid-ok", "Selectors": []}
      ]
    }
  ],
  "Version": 1
}`

	merged, sAdded, cAdded, err := MergeControlRepoJSON(sampleControlRepo, incoming)
	if err != nil {
		t.Fatalf("MergeControlRepoJSON failed: %v", err)
	}
	if sAdded != 1 || cAdded != 2 {
		t.Fatalf("expected +1 screen and +2 controls, got screens=%d controls=%d", sAdded, cAdded)
	}
	for _, want := range []string{"ctrl-guid-ventas", "ctrl-guid-guardar", "ctrl-guid-ok", "ExtraUndocumentedField"} {
		if !strings.Contains(merged, want) {
			t.Fatalf("merged controlRepo missing %q:\n%s", want, merged)
		}
	}

	incomingImg := `{"Folders":[],"Images":[{"Id":"img-3","Name":"Nuevo Icono","Screenshot":"B64"}],"Version":1}`
	mergedImg, iAdded, err := MergeImageRepoJSON(sampleImageRepo, incomingImg)
	if err != nil {
		t.Fatalf("MergeImageRepoJSON failed: %v", err)
	}
	if iAdded != 1 || !strings.Contains(mergedImg, "Boton Publicar") || !strings.Contains(mergedImg, "Nuevo Icono") {
		t.Fatalf("unexpected merged imageRepo (added=%d):\n%s", iAdded, mergedImg)
	}
}

func TestPackUnitBootstrapStubsUnresolvedUIAndAttachedOnError(t *testing.T) {
	code := strings.Join([]string{
		"SET Step TO 1",
		"WebAutomation.Click.Click BrowserInstance: Browser Control: appmask['NewPage']['BtnSubmit']",
		"    ON ERROR REPEAT 2 TIMES WAIT 2",
		"    END",
		"SET Step TO 2",
	}, "\n")

	res, err := PackUnit(code, FlowAssets{ImportMeta: robin.DefaultImportMetadata()}, Options{
		BootstrapStubs: true,
	})
	if err != nil {
		t.Fatalf("PackUnit failed: %v", err)
	}
	if res.HasBlockingErrors(false) {
		t.Fatalf("expected 0 blocking errors in BootstrapStubs mode, got: lint=%+v missingCtrl=%+v", res.LintIssues, res.MissingControls)
	}
	if len(res.StubbedLines) != 1 || res.StubbedLines[0].Line != 2 {
		t.Fatalf("expected 1 stubbed line at line 2, got: %+v", res.StubbedLines)
	}
	if !strings.Contains(res.Payload, "# TODO_CAPTURE_UI (appmask['NewPage']['BtnSubmit']): WebAutomation.Click.Click") {
		t.Fatalf("expected unresolved UI action to be stubbed:\n%s", res.Payload)
	}
	if !strings.Contains(res.Payload, "# TODO_CAPTURE_UI (on-error): ON ERROR REPEAT 2 TIMES WAIT 2") {
		t.Fatalf("expected attached ON ERROR block to be stubbed too:\n%s", res.Payload)
	}
	if !strings.Contains(res.Payload, "SET Step TO 1\r\n") || !strings.Contains(res.Payload, "SET Step TO 2\r\n") {
		t.Fatalf("expected surrounding valid actions to remain intact:\n%s", res.Payload)
	}
}
