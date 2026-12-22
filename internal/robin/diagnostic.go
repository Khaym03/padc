package robin

// Layer identifies which validation layer produced a Diagnostic.
type Layer string

const (
	LayerSyntax Layer = "SYNTAX"
	LayerKB     Layer = "KB"
	LayerRefs   Layer = "REFS"
	LayerStatic Layer = "STATIC"
)

// Diagnostic is the unified finding structure emitted by all validation layers.
type Diagnostic struct {
	Layer      Layer        `json:"layer"`
	Severity   LintSeverity `json:"severity"`
	File       string       `json:"file,omitempty"`
	Unit       string       `json:"unit,omitempty"`
	Line       int          `json:"line,omitempty"`
	Rule       string       `json:"rule"`
	Message    string       `json:"message"`
	Suggestion string       `json:"suggestion,omitempty"`
	Snippet    string       `json:"snippet,omitempty"`
}

// ActionCatalog abstracts the Classic Robin Action KB so internal/robin stays stdlib-only.
type ActionCatalog interface {
	LookupAction(id string) (ActionSpec, bool)
	HasModule(module string) bool
	SuggestActionIDs(query string, limit int) []string
}

// ActionSpec captures the subset of Action KB fields needed by Layers 1 and 2.
type ActionSpec struct {
	ActionID         string
	Module           string
	InputParams      []InputParamSpec
	OutputParams     []string
	SiblingSelectors []string
	ErrorHandling    *ErrorHandlingSpec
}

// InputParamSpec describes a single action input parameter for KB validation.
type InputParamSpec struct {
	Name       string
	Type       string
	EnumValues []string
}

// ErrorHandlingSpec describes whether an action supports ON ERROR and its declared error names.
type ErrorHandlingSpec struct {
	OnError bool
	Errors  []string
}

// CheckOptions controls unit validation behavior across Layers 1 and 2.
type CheckOptions struct {
	File                 string
	Unit                 string
	KnownVars            []string
	IsSubflow            bool
	AllowCloudConnectors bool
}

// CheckUnitResult contains diagnostics and statistics from CheckUnit.
type CheckUnitResult struct {
	Diagnostics []Diagnostic
	ActionLines int
	ErrorCount  int
}
