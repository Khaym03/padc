package controls

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Summary is a compact, AI-friendly representation of PAD's controlRepo.appmask with screenshots stripped.
type Summary struct {
	Version      string          `json:"version,omitempty"`
	ScreenCount  int             `json:"screen_count"`
	ControlCount int             `json:"control_count"`
	Screens      []ScreenSummary `json:"screens"`
}

// ScreenSummary summarizes a single window/web-page container in controlRepo.appmask.
type ScreenSummary struct {
	Name        string           `json:"name"`
	ElementType string           `json:"element_type,omitempty"`
	ProcessName string           `json:"process_name,omitempty"`
	Selectors   []string         `json:"selectors,omitempty"`
	Controls    []ControlSummary `json:"controls,omitempty"`
}

// ControlSummary summarizes a single UI element and its active selectors.
type ControlSummary struct {
	Name        string   `json:"name"`
	ElementType string   `json:"element_type,omitempty"`
	Protocol    string   `json:"protocol,omitempty"`
	Selectors   []string `json:"selectors,omitempty"`
}

type rawControlRepo struct {
	Version any         `json:"Version"`
	Screens []rawScreen `json:"Screens"`
}

type rawScreen struct {
	Name            string        `json:"Name"`
	ElementTypeName string        `json:"ElementTypeName"`
	ProcessName     string        `json:"ProcessName"`
	Selectors       []rawSelector `json:"Selectors"`
	Controls        []rawControl  `json:"Controls"`
}

type rawControl struct {
	Name               string        `json:"Name"`
	ElementTypeName    string        `json:"ElementTypeName"`
	AutomationProtocol string        `json:"AutomationProtocol"`
	Selectors          []rawSelector `json:"Selectors"`
}

type rawSelector struct {
	Name           string       `json:"Name"`
	Ignore         bool         `json:"Ignore"`
	IsCustom       bool         `json:"IsCustom"`
	CustomSelector string       `json:"CustomSelector"`
	Elements       []rawElement `json:"Elements"`
}

type rawElement struct {
	Tag         string         `json:"Tag"`
	CustomTag   string         `json:"CustomTag"`
	CustomValue string         `json:"CustomValue"`
	Ignore      bool           `json:"Ignore"`
	Attributes  []rawAttribute `json:"Attributes"`
}

type rawAttribute struct {
	Name                string `json:"Name"`
	Operation           string `json:"Operation"`
	Value               any    `json:"Value"`
	Ignore              bool   `json:"Ignore"`
	IsDisabledAttribute bool   `json:"IsDisabledAttribute"`
}

// Summarize parses a raw controlRepo.appmask JSON string and returns a compact summary without screenshots.
func Summarize(rawJSON string) (*Summary, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(rawJSON, "\uFEFF"))
	if trimmed == "" {
		return nil, nil
	}

	var raw rawControlRepo
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("unmarshal controlRepo.appmask: %w", err)
	}

	sum := &Summary{
		ScreenCount: len(raw.Screens),
		Screens:     make([]ScreenSummary, 0, len(raw.Screens)),
	}
	if raw.Version != nil {
		sum.Version = fmt.Sprint(raw.Version)
	}

	for _, sc := range raw.Screens {
		ss := ScreenSummary{
			Name:        sc.Name,
			ElementType: sc.ElementTypeName,
			ProcessName: sc.ProcessName,
			Selectors:   formatSelectors(sc.Selectors),
			Controls:    make([]ControlSummary, 0, len(sc.Controls)),
		}
		for _, ctrl := range sc.Controls {
			cs := ControlSummary{
				Name:        ctrl.Name,
				ElementType: ctrl.ElementTypeName,
				Protocol:    ctrl.AutomationProtocol,
				Selectors:   formatSelectors(ctrl.Selectors),
			}
			ss.Controls = append(ss.Controls, cs)
			sum.ControlCount++
		}
		sum.Screens = append(sum.Screens, ss)
	}

	return sum, nil
}

func formatSelectors(sels []rawSelector) []string {
	var out []string
	for _, sel := range sels {
		if sel.Ignore {
			continue
		}
		if sel.IsCustom && strings.TrimSpace(sel.CustomSelector) != "" {
			out = append(out, strings.TrimSpace(sel.CustomSelector))
			continue
		}
		if rendered := renderElements(sel.Elements); rendered != "" {
			out = append(out, rendered)
		}
	}
	return out
}

func renderElements(elems []rawElement) string {
	var parts []string
	for _, el := range elems {
		if el.Ignore {
			continue
		}
		tag := strings.TrimSpace(el.CustomTag)
		if tag == "" {
			tag = strings.TrimSpace(el.Tag)
		}
		if tag == "" {
			tag = "*"
		}

		var attrs []string
		for _, a := range el.Attributes {
			if a.Ignore || a.IsDisabledAttribute {
				continue
			}
			op := formatOp(a.Operation)
			attrs = append(attrs, fmt.Sprintf(`%s%s%q`, a.Name, op, fmt.Sprint(a.Value)))
		}
		if len(attrs) > 0 {
			parts = append(parts, fmt.Sprintf("%s[%s]", tag, strings.Join(attrs, ", ")))
		} else {
			parts = append(parts, tag)
		}
	}
	return strings.Join(parts, " > ")
}

func formatOp(op string) string {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "", "equalto", "equals", "=":
		return "="
	case "notequalto", "notequals", "!=":
		return "!="
	case "contains":
		return "*="
	case "startswith":
		return "^="
	case "endswith":
		return "$="
	case "regexmatch":
		return "~="
	default:
		return " " + op + " "
	}
}
