package kb

import (
	"slices"
	"strings"
	"unicode"
)

// SearchOptions filters and limits KB search results.
type SearchOptions struct {
	Module string
	Limit  int
}

// SearchResult is a compact, ranked hit from Index.Search.
type SearchResult struct {
	Score           int    `json:"score"`
	ActionID        string `json:"action_id"`
	Module          string `json:"module"`
	Kind            string `json:"kind"`
	Selector        string `json:"selector,omitempty"`
	Template        string `json:"template"`
	NeedsUISelector bool   `json:"needs_ui_selector"`
}

// Search queries the Action KB using deterministic ranking:
// exact actionId > prefix actionId > exact selector > token/word-boundary > substring > fuzzy subsequence.
func (idx *Index) Search(query string, opts SearchOptions) []SearchResult {
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}

	var candidates []*Action
	if mod := strings.TrimSpace(opts.Module); mod != "" {
		candidates = idx.byModule[strings.ToLower(mod)]
	} else {
		candidates = make([]*Action, len(idx.kb.Actions))
		for i := range idx.kb.Actions {
			candidates[i] = &idx.kb.Actions[i]
		}
	}

	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		results := make([]SearchResult, 0, min(len(candidates), limit))
		sorted := slices.Clone(candidates)
		slices.SortFunc(sorted, func(a, b *Action) int {
			return strings.Compare(strings.ToLower(a.ActionID), strings.ToLower(b.ActionID))
		})
		for i := range min(len(sorted), limit) {
			a := sorted[i]
			results = append(results, SearchResult{
				Score:           1,
				ActionID:        a.ActionID,
				Module:          a.Module,
				Kind:            a.Kind,
				Selector:        a.Selector,
				Template:        a.Template,
				NeedsUISelector: a.NeedsUISelector,
			})
		}
		return results
	}

	tokens := strings.Fields(q)
	results := make([]SearchResult, 0, 32)
	for _, a := range candidates {
		score := scoreAction(a, q, tokens)
		if score <= 0 {
			continue
		}
		results = append(results, SearchResult{
			Score:           score,
			ActionID:        a.ActionID,
			Module:          a.Module,
			Kind:            a.Kind,
			Selector:        a.Selector,
			Template:        a.Template,
			NeedsUISelector: a.NeedsUISelector,
		})
	}

	slices.SortFunc(results, func(a, b SearchResult) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		return strings.Compare(strings.ToLower(a.ActionID), strings.ToLower(b.ActionID))
	})

	if len(results) > limit {
		return results[:limit]
	}
	return results
}

// SuggestActionIDs returns up to limit likely action IDs similar to query.
func (idx *Index) SuggestActionIDs(query string, limit int) []string {
	if limit <= 0 {
		limit = 3
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}

	modPrefix, _, hasDot := strings.Cut(q, ".")
	var pool []*Action
	if hasDot {
		pool = idx.byModule[modPrefix]
	}
	if len(pool) == 0 {
		pool = make([]*Action, len(idx.kb.Actions))
		for i := range idx.kb.Actions {
			pool[i] = &idx.kb.Actions[i]
		}
	}

	type scored struct {
		id   string
		dist int
	}
	items := make([]scored, 0, len(pool))
	for _, a := range pool {
		alow := strings.ToLower(a.ActionID)
		d := levenshtein(q, alow)
		if strings.Contains(alow, q) || strings.Contains(q, alow) {
			d = max(0, d-8)
		}
		if hasDot && strings.HasPrefix(alow, modPrefix+".") {
			d = max(0, d-3)
		}
		items = append(items, scored{id: a.ActionID, dist: d})
	}

	slices.SortFunc(items, func(a, b scored) int {
		if a.dist != b.dist {
			return a.dist - b.dist
		}
		return strings.Compare(a.id, b.id)
	})

	n := min(limit, len(items))
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, items[i].id)
	}
	return out
}

func scoreAction(a *Action, query string, tokens []string) int {
	idLow := strings.ToLower(a.ActionID)
	selLow := strings.ToLower(a.Selector)
	modLow := strings.ToLower(a.Module)

	switch {
	case idLow == query:
		return 1000
	case strings.HasPrefix(idLow, query):
		return 850
	case selLow != "" && selLow == query:
		return 800
	case selLow != "" && strings.HasPrefix(selLow, query):
		return 680
	}

	if len(tokens) == 1 && isWordBoundaryMatch(idLow, query) {
		return 620
	}
	if strings.Contains(idLow, query) {
		return 520
	}

	// Build searchable haystack once only when direct actionId checks didn't match.
	var hay strings.Builder
	hay.WriteString(idLow)
	hay.WriteByte(' ')
	hay.WriteString(modLow)
	hay.WriteByte(' ')
	hay.WriteString(selLow)
	hay.WriteByte(' ')
	hay.WriteString(strings.ToLower(a.Template))
	for _, p := range a.InputParams {
		hay.WriteByte(' ')
		hay.WriteString(strings.ToLower(p.Name))
	}
	for _, p := range a.OutputParams {
		hay.WriteByte(' ')
		hay.WriteString(strings.ToLower(p.Name))
	}
	hayStr := hay.String()

	allMatch := true
	score := 0
	for _, tok := range tokens {
		switch {
		case isWordBoundaryMatch(idLow, tok):
			score += 180
		case strings.Contains(idLow, tok):
			score += 130
		case modLow == tok:
			score += 110
		case strings.Contains(hayStr, tok):
			score += 60
		default:
			allMatch = false
		}
	}
	if allMatch && score > 0 {
		return min(500, score)
	}

	if len(tokens) == 1 && isSubsequence(qWithoutSpaces(query), idLow) {
		return 40
	}
	return 0
}

func qWithoutSpaces(s string) string {
	return strings.ReplaceAll(s, " ", "")
}

func isWordBoundaryMatch(hay, needle string) bool {
	if needle == "" {
		return false
	}
	start := 0
	for {
		pos := strings.Index(hay[start:], needle)
		if pos < 0 {
			return false
		}
		abs := start + pos
		if abs == 0 {
			return true
		}
		prev := rune(hay[abs-1])
		if prev == '.' || prev == '_' || !unicode.IsLetter(prev) && !unicode.IsDigit(prev) {
			return true
		}
		start = abs + 1
	}
}

func isSubsequence(needle, hay string) bool {
	if needle == "" {
		return false
	}
	ni := 0
	for hi := 0; hi < len(hay) && ni < len(needle); hi++ {
		if hay[hi] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

func levenshtein(a, b string) int {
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
