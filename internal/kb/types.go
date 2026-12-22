// Package kb loads, caches, searches, updates, and renders the offline Classic Robin Action Knowledge Base.
package kb

// ActionKB mirrors the upstream PAD_Robin_ActionKB.json schema (Classic Robin).
type ActionKB struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Date        string   `json:"date"`
	PADBuild    string   `json:"pad_build"`
	License     string   `json:"license"`
	Description string   `json:"description"`
	Modules     []string `json:"modules"`
	Actions     []Action `json:"actions"`
}

// Action describes a single Classic Robin action or selector variant.
type Action struct {
	ActionID         string         `json:"actionId"`
	Module           string         `json:"module"`
	Kind             string         `json:"kind"`
	Selector         string         `json:"selector,omitempty"`
	Template         string         `json:"template"`
	GoldenExample    string         `json:"golden_example"`
	InputParams      []InputParam   `json:"input_params"`
	OutputParams     []OutputParam  `json:"output_params"`
	RequiredParams   []string       `json:"required_params,omitempty"`
	Constraints      map[string]any `json:"constraints,omitempty"`
	SiblingSelectors []string       `json:"sibling_selectors,omitempty"`
	NeedsUISelector  bool           `json:"needs_ui_selector"`
	ErrorHandling    *ErrorHandling `json:"error_handling,omitempty"`
	Validation       string         `json:"validation,omitempty"`
}

// InputParam describes an input parameter of a Classic Robin action.
type InputParam struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Required   bool     `json:"required"`
	EnumValues []string `json:"enumValues,omitempty"`
}

// OutputParam describes an output parameter (`Name=> Var`) of a Classic Robin action.
type OutputParam struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ErrorHandling captures whether an action supports ON ERROR and its declared error names.
type ErrorHandling struct {
	OnError bool     `json:"on_error"`
	Errors  []string `json:"errors"`
}

// TypeReference mirrors the upstream PAD_Robin_TypeReference.json schema.
type TypeReference struct {
	Name        string      `json:"name"`
	Version     string      `json:"version"`
	Date        string      `json:"date"`
	Description string      `json:"description"`
	TotalTypes  int         `json:"total_types"`
	Types       []TypeEntry `json:"types"`
}

// TypeEntry describes one Classic Robin parameter type syntax rule.
type TypeEntry struct {
	Type        string `json:"type"`
	Category    string `json:"category"`
	Example     string `json:"example"`
	Description string `json:"description"`
	Format      string `json:"format"`
}

// SourceInfo summarizes which KB source is active and its metadata.
type SourceInfo struct {
	Source      string `json:"source"` // "embedded" or "cache"
	Version     string `json:"version"`
	PADBuild    string `json:"pad_build"`
	ActionCount int    `json:"action_count"`
	ModuleCount int    `json:"module_count"`
	TypeCount   int    `json:"type_count"`
	CacheDir    string `json:"cache_dir,omitempty"`
}

// ModuleSummary reports the action count for a single PAD module.
type ModuleSummary struct {
	Name        string `json:"name"`
	ActionCount int    `json:"action_count"`
}
