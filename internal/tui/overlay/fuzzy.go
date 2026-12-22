// Package overlay provides centered modal overlays for the padc TUI:
// Command Palette, Help, Theme Picker, and Confirm.
package overlay

import (
	"strings"
	"unicode"
)

// MatchScore ranks query against label:
// start of label (1000) > word boundary (700) > substring (400) > subsequence (100), else 0.
func MatchScore(query, label string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 1
	}
	l := strings.ToLower(label)
	if strings.HasPrefix(l, q) {
		return 1000 - min(len(l)-len(q), 200)
	}
	if isWordBoundary(l, q) {
		return 700 - min(len(l)-len(q), 200)
	}
	if idx := strings.Index(l, q); idx >= 0 {
		return 400 - min(idx, 150)
	}
	if isSubseq(q, l) {
		return 100
	}
	return 0
}

func isWordBoundary(hay, needle string) bool {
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
		if !unicode.IsLetter(prev) && !unicode.IsDigit(prev) {
			return true
		}
		start = abs + 1
	}
}

func isSubseq(needle, hay string) bool {
	ni := 0
	for hi := 0; hi < len(hay) && ni < len(needle); hi++ {
		if hay[hi] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}
