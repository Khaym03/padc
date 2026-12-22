package robin

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reQualifiedEnum = regexp.MustCompile(`^([A-Za-z]\w*)\.([A-Za-z]\w*)\.(\w+)$`)
	reBareEnumIdent = regexp.MustCompile(`^[A-Za-z_]\w*$`)
)

func validateActionKB(
	line int,
	pa ParsedAction,
	rec ActionSpec,
	catalog ActionCatalog,
	defined map[string]struct{},
	reported map[string]struct{},
	usesIn func(int, string),
	varName func(int, string, string),
	add func(Layer, int, string, string, string),
) {
	inputs := make(map[string]InputParamSpec, len(rec.InputParams))
	for _, p := range rec.InputParams {
		inputs[strings.ToLower(p.Name)] = p
	}
	outputs := make(map[string]struct{}, len(rec.OutputParams))
	for _, o := range rec.OutputParams {
		outputs[strings.ToLower(o)] = struct{}{}
	}

	seenArgs := make(map[string]struct{}, len(pa.Args))
	for _, a := range pa.Args {
		key := strings.ToLower(a.Name)
		if _, dup := seenArgs[key]; dup {
			add(LayerKB, line, "duplicate-argument",
				fmt.Sprintf("%s sets argument %q twice", rec.ActionID, a.Name),
				"keep only one value for "+a.Name)
		}
		seenArgs[key] = struct{}{}

		param, ok := inputs[key]
		if !ok {
			sugg := suggestSiblingSelector(catalog, rec.SiblingSelectors, a.Name)
			add(LayerKB, line, "unknown-argument",
				fmt.Sprintf("%s has no argument %q", rec.ActionID, a.Name),
				sugg)
			continue
		}

		// Enum checks: qualified Module.Type.Value or unqualified bare enum literal.
		if len(param.EnumValues) > 0 {
			if m := reQualifiedEnum.FindStringSubmatch(a.Value); m != nil {
				if !containsFold(param.EnumValues, m[3]) {
					preview := param.EnumValues
					suffix := ""
					if len(preview) > 8 {
						preview = preview[:8]
						suffix = ", ..."
					}
					add(LayerKB, line, "invalid-enum-value",
						fmt.Sprintf("%s %s: %q is not a valid value of %s.%s", rec.ActionID, a.Name, m[3], m[1], m[2]),
						fmt.Sprintf("valid values: %s%s", strings.Join(preview, ", "), suffix))
				}
				continue
			}
			if reBareEnumIdent.MatchString(a.Value) {
				if _, isVar := defined[strings.ToLower(a.Value)]; !isVar && containsFold(param.EnumValues, a.Value) {
					reported[strings.ToLower(a.Value)] = struct{}{}
					add(LayerKB, line, "unqualified-enum",
						fmt.Sprintf("%s %s: enum value %q must be qualified with module and type", rec.ActionID, a.Name, a.Value),
						fmt.Sprintf("use %s.%s.%s", rec.Module, param.Type, a.Value))
					continue
				}
			}
		}

		usesIn(line, a.Value)
	}

	for _, o := range pa.Outputs {
		if _, ok := outputs[strings.ToLower(o.Name)]; !ok {
			add(LayerKB, line, "unknown-output",
				fmt.Sprintf("%s has no output %q", rec.ActionID, o.Name),
				"check output_params with: padc kb show "+rec.ActionID)
		}
		varName(line, o.Var, "output variable")
	}
}

func suggestSiblingSelector(catalog ActionCatalog, siblings []string, argName string) string {
	for _, sibID := range siblings {
		sib, ok := catalog.LookupAction(sibID)
		if !ok {
			continue
		}
		for _, p := range sib.InputParams {
			if strings.EqualFold(p.Name, argName) {
				return fmt.Sprintf("use sibling selector: %s", sib.ActionID)
			}
		}
	}
	return ""
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}
