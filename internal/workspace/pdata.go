package workspace

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// PData represents the decoded JSON payload stored inside PAD's local Base64-encoded pData file.
type PData struct {
	FlowID                          string               `json:"FlowId"`
	FlowName                        string               `json:"FlowName"`
	ETag                            string               `json:"ETag"`
	ComponentChangesetVersionID     string               `json:"ComponentChangesetVersionId"`
	ControlRepoBinaryID             string               `json:"ControlRepoBinaryId"`
	ControlRepoETag                 string               `json:"ControlRepoETag"`
	FlowManifestBinaryID            string               `json:"FlowManifestBinaryId"`
	FlowManifestETag                string               `json:"FlowManifestETag"`
	FlowGeneratedBy                 string               `json:"FlowGeneratedBy"`
	ScriptType                      int                  `json:"ScriptType"`
	DisableScreenshotCaptureOnError bool                 `json:"DisableScreenshotCaptureOnError"`
	Arguments                       []Argument           `json:"Arguments"`
	ConnectionReferences            []PDataConnectionRef `json:"ConnectionReferences"`
	Credentials                     []json.RawMessage    `json:"Credentials"`
	DesktopFlowModules              []json.RawMessage    `json:"DesktopFlowModules"`
	SerializedProject               SerializedProject    `json:"SerializedProject"`
}

// PDataConnectionRef models an entry inside pData.ConnectionReferences.
type PDataConnectionRef struct {
	API struct {
		Name string `json:"Name"`
	} `json:"Api"`
	DisplayName           string `json:"DisplayName"`
	IsDisabled            bool   `json:"IsDisabled"`
	LogicalName           string `json:"LogicalName"`
	Name                  string `json:"Name"`
	ConnectionDisplayName string `json:"ConnectionDisplayName"`
	PadInternalID         string `json:"PadInternalId"`
	IsEmbedded            bool   `json:"IsEmbedded"`
}

// Argument represents an input or output variable declared on a Power Automate Desktop flow.
type Argument struct {
	Name         string          `json:"Name"`
	FriendlyName string          `json:"FriendlyName"`
	Description  string          `json:"Description"`
	Type         int             `json:"Type"`
	ValueType    *int            `json:"ValueType"`
	ValueFormat  *int            `json:"ValueFormat"`
	IsOptional   bool            `json:"IsOptional"`
	DefaultValue json.RawMessage `json:"DefaultValue"`
}

// HasDefaultValue reports whether this argument declares a non-empty, non-null DefaultValue.
func (a Argument) HasDefaultValue() bool {
	trimmed := strings.TrimSpace(string(a.DefaultValue))
	if trimmed == "" || trimmed == "null" || trimmed == `""` {
		return false
	}
	return true
}

// DefaultValueString returns the unquoted string representation of DefaultValue, or empty when absent.
func (a Argument) DefaultValueString() string {
	if !a.HasDefaultValue() {
		return ""
	}
	var s string
	if err := json.Unmarshal(a.DefaultValue, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(a.DefaultValue))
}

// Direction returns a human-readable direction label for PAD's Argument.Type enum.
func (a Argument) Direction() string {
	switch a.Type {
	case 1:
		return "Input"
	case 2:
		return "Output"
	default:
		return fmt.Sprintf("Unknown(%d)", a.Type)
	}
}

// DataType returns a human-readable type label for PAD's Argument.ValueType enum.
func (a Argument) DataType() string {
	if a.ValueType == nil {
		return "Any"
	}
	switch *a.ValueType {
	case 0:
		return "Any"
	case 1:
		return "Text"
	case 2:
		return "Number"
	case 3:
		return "Boolean"
	case 4:
		return "CustomObject"
	case 5:
		return "List"
	case 6:
		return "DataTable"
	case 7:
		return "SensitiveText"
	default:
		return fmt.Sprintf("Type(%d)", *a.ValueType)
	}
}

// SerializedProject holds the flow script, UI control repositories, manifest, and dependencies inside pData.
type SerializedProject struct {
	Script               string            `json:"Script"`
	FlowManifest         string            `json:"FlowManifest"`
	FlowDependencies     string            `json:"FlowDependencies"`
	ProjectManifest      string            `json:"ProjectManifest"`
	ControlRepos         map[string]string `json:"ControlRepos"`
	ImageRepos           map[string]string `json:"ImageRepos"`
	ConnectorDefinitions map[string]string `json:"ConnectorDefinitions"`
	AdditionalFiles      map[string]string `json:"AdditionalFiles"`
}

// FlowManifest represents the parsed JSON metadata inside SerializedProject.FlowManifest.
type FlowManifest struct {
	PowerFxEnabled       bool            `json:"PowerFxEnabled"`
	EngineVersion        *EngineVersion  `json:"EngineVersion,omitempty"`
	CreatedEngineVersion *EngineVersion  `json:"CreatedEngineVersion,omitempty"`
	PowerFxVersion       *EngineVersion  `json:"PowerFxVersion,omitempty"`
	ConnectorReferences  json.RawMessage `json:"ConnectorReferences,omitempty"`
	ModuleReferences     json.RawMessage `json:"ModuleReferences,omitempty"`
}

// EngineVersion captures PAD version numbers inside flow.manifest.
type EngineVersion struct {
	Major    int `json:"Major"`
	Minor    int `json:"Minor"`
	Build    int `json:"Build"`
	Revision int `json:"Revision"`
}

func (v *EngineVersion) String() string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", v.Major, v.Minor, v.Build, v.Revision)
}

// DecodePData decodes a Base64-encoded pData payload (or raw JSON if already decoded) into a PData struct.
func DecodePData(raw []byte) (*PData, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("empty pData payload")
	}

	var jsonBytes []byte
	if strings.HasPrefix(trimmed, "{") {
		jsonBytes = []byte(trimmed)
	} else {
		// Strip any internal newlines/whitespace before Base64 decoding.
		clean := strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, trimmed)

		decoded, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(clean)
			if err != nil {
				return nil, fmt.Errorf("base64 decode pData: %w", err)
			}
		}
		jsonBytes = decoded
	}

	// Strip optional UTF-8 BOM.
	jsonBytes = []byte(strings.TrimPrefix(string(jsonBytes), "\uFEFF"))

	var pd PData
	if err := json.Unmarshal(jsonBytes, &pd); err != nil {
		return nil, fmt.Errorf("unmarshal pData JSON: %w", err)
	}
	return &pd, nil
}

// ParseManifest parses the embedded FlowManifest JSON if present.
func (p *PData) ParseManifest() *FlowManifest {
	if p == nil || strings.TrimSpace(p.SerializedProject.FlowManifest) == "" {
		return nil
	}
	var m FlowManifest
	if err := json.Unmarshal([]byte(p.SerializedProject.FlowManifest), &m); err != nil {
		return nil
	}
	return &m
}
