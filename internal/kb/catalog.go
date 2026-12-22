package kb

import "github.com/Khaym03/padc/internal/robin"

// Compile-time check that *Index satisfies robin.ActionCatalog.
var _ robin.ActionCatalog = (*Index)(nil)

// LookupAction implements robin.ActionCatalog.
func (idx *Index) LookupAction(id string) (robin.ActionSpec, bool) {
	act, ok := idx.Get(id)
	if !ok {
		return robin.ActionSpec{}, false
	}
	inputs := make([]robin.InputParamSpec, len(act.InputParams))
	for i, p := range act.InputParams {
		inputs[i] = robin.InputParamSpec{
			Name:       p.Name,
			Type:       p.Type,
			EnumValues: p.EnumValues,
		}
	}
	outputs := make([]string, len(act.OutputParams))
	for i, o := range act.OutputParams {
		outputs[i] = o.Name
	}
	var eh *robin.ErrorHandlingSpec
	if act.ErrorHandling != nil {
		eh = &robin.ErrorHandlingSpec{
			OnError: act.ErrorHandling.OnError,
			Errors:  act.ErrorHandling.Errors,
		}
	}
	return robin.ActionSpec{
		ActionID:         act.ActionID,
		Module:           act.Module,
		InputParams:      inputs,
		OutputParams:     outputs,
		SiblingSelectors: act.SiblingSelectors,
		ErrorHandling:    eh,
	}, true
}
