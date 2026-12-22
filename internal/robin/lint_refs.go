package robin

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// KnownConnection describes a known cloud ConnectionReference for Layer 3a checks.
type KnownConnection struct {
	InternalID  string
	ConnectorID string
	DisplayName string
}

// RefCatalog supplies UI control, image, and connection repositories for Layer 3a validation.
type RefCatalog struct {
	ControlRepoJSON string
	ImageRepoJSON   string
	Connections     []KnownConnection
}

// CheckRefs validates appmask[...], imgrepo[...], and External.InvokeCloudConnector references
// against refs, attaching fuzzy suggestions for unresolved items.
func CheckRefs(text string, refs RefCatalog, file, unit string) []Diagnostic {
	var diags []Diagnostic

	ctrlRefs := ExtractControlRefs(text)
	if len(ctrlRefs) > 0 {
		screens, allCandidates := parseControlIndex(refs.ControlRepoJSON)
		for _, r := range ctrlRefs {
			ctrls, ok := screens[r.Screen]
			if !ok {
				diags = append(diags, Diagnostic{
					Layer:      LayerRefs,
					Severity:   SeverityError,
					File:       file,
					Unit:       unit,
					Line:       r.Line,
					Rule:       "missing-control-screen",
					Message:    fmt.Sprintf("screen not found in controlRepo.appmask: %s", r.Key()),
					Suggestion: formatClosest(r.Key(), allCandidates),
				})
				continue
			}
			if r.Control != "" {
				if _, ok := ctrls[r.Control]; !ok {
					cands := make([]string, 0, len(ctrls))
					for name := range ctrls {
						cands = append(cands, fmt.Sprintf("appmask['%s']['%s']", r.Screen, name))
					}
					if len(cands) == 0 {
						cands = allCandidates
					}
					diags = append(diags, Diagnostic{
						Layer:      LayerRefs,
						Severity:   SeverityError,
						File:       file,
						Unit:       unit,
						Line:       r.Line,
						Rule:       "missing-control",
						Message:    fmt.Sprintf("UI control not found in controlRepo.appmask: %s", r.Key()),
						Suggestion: formatClosest(r.Key(), cands),
					})
				}
			}
		}
	}

	imgRefs := ExtractImageRefs(text)
	if len(imgRefs) > 0 {
		images, folders, allImgCands := parseImageIndex(refs.ImageRepoJSON)
		for _, r := range imgRefs {
			found := false
			if len(r.Parts) == 1 {
				_, found = images[r.Parts[0]]
			} else if len(r.Parts) >= 2 {
				_, found = folders[r.Parts[0]]
			}
			if !found {
				diags = append(diags, Diagnostic{
					Layer:      LayerRefs,
					Severity:   SeverityError,
					File:       file,
					Unit:       unit,
					Line:       r.Line,
					Rule:       "missing-image",
					Message:    fmt.Sprintf("image not found in imageRepo.imgrepo: %s", r.Key()),
					Suggestion: formatClosest(r.Key(), allImgCands),
				})
			}
		}
	}

	connUsages := ExtractConnectionUsages(text)
	if len(connUsages) > 0 {
		byID := make(map[string]KnownConnection, len(refs.Connections))
		byConnector := make(map[string][]KnownConnection)
		for _, c := range refs.Connections {
			if id := strings.ToLower(strings.TrimSpace(c.InternalID)); id != "" {
				byID[id] = c
			}
			if cid := strings.ToLower(strings.TrimSpace(c.ConnectorID)); cid != "" {
				byConnector[cid] = append(byConnector[cid], c)
			}
		}

		for _, u := range connUsages {
			idLow := strings.ToLower(strings.TrimSpace(u.InternalID))
			if _, ok := byID[idLow]; ok {
				continue
			}
			cands := byConnector[strings.ToLower(strings.TrimSpace(u.ConnectorID))]
			if idLow == "auto" && len(cands) == 1 {
				// Cleanly auto-resolvable during clip packaging.
				continue
			}
			sugg := ""
			if len(cands) > 0 {
				parts := make([]string, 0, len(cands))
				for _, cand := range cands {
					parts = append(parts, fmt.Sprintf("%s (%s)", cand.InternalID, cand.DisplayName))
				}
				sugg = "available for connector: " + strings.Join(parts, ", ")
			} else {
				sugg = "copy an action using this connector in PAD Designer and run 'padc learn'"
			}
			diags = append(diags, Diagnostic{
				Layer:      LayerRefs,
				Severity:   SeverityError,
				File:       file,
				Unit:       unit,
				Line:       u.Line,
				Rule:       "missing-connection",
				Message:    fmt.Sprintf("cloud connection %q (%s) not found in ConnectionReferences", u.InternalID, u.ConnectorID),
				Suggestion: sugg,
			})
		}
	}

	return diags
}

func parseControlIndex(rawJSON string) (map[string]map[string]struct{}, []string) {
	screens := make(map[string]map[string]struct{})
	var candidates []string
	trimmed := strings.TrimSpace(strings.TrimPrefix(rawJSON, "\uFEFF"))
	if trimmed == "" {
		return screens, candidates
	}
	var root struct {
		Screens []struct {
			Name     string `json:"Name"`
			Controls []struct {
				Name string `json:"Name"`
			} `json:"Controls"`
		} `json:"Screens"`
	}
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return screens, candidates
	}
	for _, s := range root.Screens {
		ctrls := make(map[string]struct{}, len(s.Controls))
		candidates = append(candidates, fmt.Sprintf("appmask['%s']", s.Name))
		for _, c := range s.Controls {
			ctrls[c.Name] = struct{}{}
			candidates = append(candidates, fmt.Sprintf("appmask['%s']['%s']", s.Name, c.Name))
		}
		screens[s.Name] = ctrls
	}
	return screens, candidates
}

func parseImageIndex(rawJSON string) (map[string]struct{}, map[string]struct{}, []string) {
	images := make(map[string]struct{})
	folders := make(map[string]struct{})
	var candidates []string
	trimmed := strings.TrimSpace(strings.TrimPrefix(rawJSON, "\uFEFF"))
	if trimmed == "" {
		return images, folders, candidates
	}
	var root struct {
		Images []struct {
			Name string `json:"Name"`
		} `json:"Images"`
		Folders []struct {
			Name string `json:"Name"`
		} `json:"Folders"`
	}
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return images, folders, candidates
	}
	for _, im := range root.Images {
		images[im.Name] = struct{}{}
		candidates = append(candidates, fmt.Sprintf("imgrepo['%s']", im.Name))
	}
	for _, f := range root.Folders {
		folders[f.Name] = struct{}{}
	}
	return images, folders, candidates
}

func formatClosest(target string, candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	type scored struct {
		val  string
		dist int
	}
	tLow := strings.ToLower(target)
	list := make([]scored, 0, len(candidates))
	for _, c := range candidates {
		cLow := strings.ToLower(c)
		d := runeLevenshtein(tLow, cLow)
		if strings.Contains(cLow, tLow) || strings.Contains(tLow, cLow) {
			d = max(0, d-5)
		}
		list = append(list, scored{val: c, dist: d})
	}
	slices.SortFunc(list, func(a, b scored) int {
		if a.dist != b.dist {
			return a.dist - b.dist
		}
		return strings.Compare(a.val, b.val)
	})
	n := min(3, len(list))
	top := make([]string, 0, n)
	for i := range n {
		top = append(top, list[i].val)
	}
	return "did you mean: " + strings.Join(top, ", ")
}

func runeLevenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}
