package controls

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummarizeStripsScreenshotsAndFormatsSelectors(t *testing.T) {
	raw := `{
  "Version": "2.0",
  "Screens": [
    {
      "Name": "Dynamics Window",
      "ElementTypeName": "Window",
      "ProcessName": "msedge",
      "ScreenShot": "HUGE_BASE64_SCREENSHOT_DATA_SHOULD_NOT_APPEAR",
      "Selectors": [
        {
          "Name": "Default",
          "IsCustom": false,
          "Ignore": false,
          "Elements": [
            {
              "Tag": "window",
              "Ignore": false,
              "Attributes": [
                {"Name": "Name", "Operation": "Contains", "Value": "Dynamics", "Ignore": false},
                {"Name": "IgnoredAttr", "Operation": "EqualTo", "Value": "X", "Ignore": true}
              ]
            }
          ]
        }
      ],
      "Controls": [
        {
          "Name": "Span 'Ventas'",
          "ElementTypeName": "Span",
          "AutomationProtocol": "uia3",
          "ScreenShot": "ANOTHER_HUGE_BASE64",
          "Selectors": [
            {
              "Name": "Custom",
              "IsCustom": true,
              "Ignore": false,
              "CustomSelector": " > body > span[Text=\"Ventas\"]"
            },
            {
              "Name": "IgnoredSel",
              "IsCustom": true,
              "Ignore": true,
              "CustomSelector": "should-be-skipped"
            }
          ]
        }
      ]
    }
  ]
}`

	sum, err := Summarize(raw)
	if err != nil {
		t.Fatalf("Summarize failed: %v", err)
	}
	if sum.ScreenCount != 1 || sum.ControlCount != 1 {
		t.Fatalf("unexpected counts: %+v", sum)
	}
	if got := sum.Screens[0].Selectors[0]; got != `window[Name*="Dynamics"]` {
		t.Fatalf("unexpected screen selector: %q", got)
	}
	ctrl := sum.Screens[0].Controls[0]
	if len(ctrl.Selectors) != 1 || ctrl.Selectors[0] != `> body > span[Text="Ventas"]` {
		t.Fatalf("unexpected control selectors: %+v", ctrl.Selectors)
	}

	b, _ := json.Marshal(sum)
	if strings.Contains(string(b), "HUGE_BASE64") {
		t.Fatalf("screenshot leaked into summary JSON")
	}
}
