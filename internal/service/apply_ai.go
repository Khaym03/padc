package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/workspace"
)

// AIFileChange represents a single flow file parsed from a web AI Markdown response.
type AIFileChange struct {
	Path    string
	Content string
}

// AIFilePreview describes what applying one file from an AI response will do.
type AIFilePreview struct {
	Path   string `json:"path"`
	Action string `json:"action"` // "create", "update", or "unchanged"
	Lines  int    `json:"lines"`
}

// AIApplyPreview summarizes all file changes parsed from an AI response before writing.
type AIApplyPreview struct {
	Flow  string          `json:"flow"`
	Files []AIFilePreview `json:"files"`
}

// AIApplyResult summarizes the outcome of writing parsed AI files into a flow folder.
type AIApplyResult struct {
	Flow      string   `json:"flow"`
	Created   int      `json:"created"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Files     []string `json:"files"`
}

var (
	fenceOpenRe     = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	attrFileRe      = regexp.MustCompile(`(?i)\b(?:file|path|filename)\s*=\s*(?:"([^"]+)"|'([^']+)'|(\S+))`)
	headingPathRe   = regexp.MustCompile(`(?i)(?:^|\s)(?:file|archivo|path|ruta)\s*:\s*` + "`?" + `([^` + "`" + `\r\n]+)` + "`?")
	inlineBacktickR = regexp.MustCompile("`([^`]+)`")
	bareAllowedRe   = regexp.MustCompile(`(?i)(?:^|[\s*(])(\.?[\\/]?subflows[\\/][^\\/*?"<>|:]+\.robin|main\.robin|flow\.io\.json|flow\.summary\.md)(?:$|[\s*),.:;])`)
)

// ParseAIResponse extracts flow files from fenced Markdown code blocks in a web AI response.
// Duplicate entries for the same normalized path keep the last occurrence.
func ParseAIResponse(text string) ([]AIFileChange, error) {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	order := make([]string, 0)
	byPath := make(map[string]string)

	i := 0
	for i < len(lines) {
		m := fenceOpenRe.FindStringSubmatch(lines[i])
		if m == nil {
			i++
			continue
		}
		fenceMarker := m[1]
		fenceChar := fenceMarker[0]
		fenceLen := len(fenceMarker)
		info := strings.TrimSpace(m[2])

		bodyStart := i + 1
		bodyEnd := -1
		for j := bodyStart; j < len(lines); j++ {
			trimmed := strings.TrimLeft(lines[j], " ")
			if len(lines[j])-len(trimmed) > 3 {
				continue
			}
			if isFenceClose(trimmed, fenceChar, fenceLen) {
				bodyEnd = j
				break
			}
		}
		if bodyEnd == -1 {
			break
		}

		rawPath, explicit := extractFencePath(info)
		if rawPath == "" {
			if prev := prevNonEmptyLine(lines, i); prev != "" {
				rawPath = extractLinePath(prev)
			}
		}

		if rawPath != "" {
			canonical, err := validateAIFlowPath(rawPath)
			if err != nil {
				if explicit {
					return nil, err
				}
				// Ignore unrequested code blocks whose preceding prose wasn't a valid flow path.
			} else {
				content := strings.Join(lines[bodyStart:bodyEnd], "\n")
				if content != "" && !strings.HasSuffix(content, "\n") {
					content += "\n"
				}
				if _, exists := byPath[canonical]; !exists {
					order = append(order, canonical)
				}
				byPath[canonical] = content
			}
		}

		i = bodyEnd + 1
	}

	out := make([]AIFileChange, 0, len(order))
	for _, p := range order {
		content := byPath[p]
		if p == "flow.io.json" && !json.Valid([]byte(content)) {
			return nil, fmt.Errorf("invalid JSON in flow.io.json")
		}
		out = append(out, AIFileChange{Path: p, Content: content})
	}
	return out, nil
}

func isFenceClose(line string, ch byte, minLen int) bool {
	count := 0
	for count < len(line) && line[count] == ch {
		count++
	}
	if count < minLen {
		return false
	}
	return strings.TrimSpace(line[count:]) == ""
}

func extractFencePath(info string) (path string, explicit bool) {
	if m := attrFileRe.FindStringSubmatch(info); m != nil {
		for _, g := range m[1:] {
			if g != "" {
				return strings.TrimSpace(g), true
			}
		}
	}
	fields := strings.FieldsSeq(info)
	for f := range fields {
		cleaned := strings.Trim(f, `"'`+"`")
		if looksLikePath(cleaned) {
			return cleaned, true
		}
	}
	return "", false
}

func looksLikePath(s string) bool {
	if s == "" {
		return false
	}
	if strings.ContainsAny(s, `/\`) {
		return true
	}
	lower := strings.ToLower(s)
	return strings.HasSuffix(lower, ".robin") || lower == "flow.io.json" || lower == "flow.summary.md"
}

func prevNonEmptyLine(lines []string, before int) string {
	for i := before - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t != "" {
			return t
		}
	}
	return ""
}

func extractLinePath(line string) string {
	if m := headingPathRe.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	for _, m := range inlineBacktickR.FindAllStringSubmatch(line, -1) {
		cand := strings.TrimSpace(m[1])
		if _, err := validateAIFlowPath(cand); err == nil {
			return cand
		}
	}
	if m := bareAllowedRe.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func validateAIFlowPath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, `\`, "/")
	if len(s) >= 2 && s[1] == ':' {
		return "", fmt.Errorf("invalid flow file path %q", raw)
	}
	for strings.HasPrefix(s, "./") {
		s = strings.TrimPrefix(s, "./")
	}
	s = strings.TrimPrefix(s, "/")
	if s == "" || strings.Contains(s, "..") || strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("invalid flow file path %q", raw)
	}

	switch strings.ToLower(s) {
	case "main.robin":
		return "main.robin", nil
	case "flow.io.json":
		return "flow.io.json", nil
	case "flow.summary.md":
		return "flow.summary.md", nil
	}

	parts := strings.Split(s, "/")
	if len(parts) == 2 && strings.EqualFold(parts[0], "subflows") {
		name := parts[1]
		if !strings.HasSuffix(strings.ToLower(name), ".robin") || name == ".robin" {
			return "", fmt.Errorf("invalid subflow file path %q", raw)
		}
		if strings.ContainsAny(name, `<>:"/\|?*`) {
			return "", fmt.Errorf("invalid subflow file name %q", raw)
		}
		return "subflows/" + name, nil
	}
	return "", fmt.Errorf("disallowed flow file path %q (allowed: main.robin, subflows/<Name>.robin, flow.io.json, flow.summary.md)", raw)
}

func (s *Service) resolveSingleFlowDir(flow string) (string, string, error) {
	if strings.TrimSpace(flow) == "" {
		return "", "", fmt.Errorf("flow name or GUID is required")
	}
	outDir := s.effectiveFlowsDir("")
	flowDirs, err := resolveExportedFlowDirs(outDir, flow)
	if err != nil {
		return "", "", fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return "", "", fmt.Errorf("exported flow %q not found in %q", flow, outDir)
	}
	if len(flowDirs) > 1 {
		return "", "", fmt.Errorf("flow filter %q matched multiple flows; be more specific", flow)
	}
	flowDir := flowDirs[0]
	flowName := filepath.Base(flowDir)
	if meta, err := readFlowMetaFile(flowDir); err == nil && meta.FlowName != "" {
		flowName = meta.FlowName
	}
	return flowDir, flowName, nil
}

func countTotalLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func resolveTargetPath(flowDir, rel string) string {
	if rel == "main.robin" {
		if _, err := os.Stat(filepath.Join(flowDir, "Main.robin")); err == nil {
			return filepath.Join(flowDir, "Main.robin")
		}
		if _, err := os.Stat(filepath.Join(flowDir, "main.robin")); err == nil {
			return filepath.Join(flowDir, "main.robin")
		}
	}
	return filepath.Join(flowDir, filepath.FromSlash(rel))
}

// PreviewAIResponse parses a web AI response and reports which files would be created, updated, or left unchanged.
func (s *Service) PreviewAIResponse(flow, text string) (AIApplyPreview, error) {
	flowDir, flowName, err := s.resolveSingleFlowDir(flow)
	if err != nil {
		return AIApplyPreview{}, err
	}
	changes, err := ParseAIResponse(text)
	if err != nil {
		return AIApplyPreview{}, err
	}
	files := make([]AIFilePreview, 0, len(changes))
	for _, c := range changes {
		target := resolveTargetPath(flowDir, c.Path)
		action := "create"
		if raw, err := os.ReadFile(target); err == nil {
			if normalizeCompare(string(raw)) == normalizeCompare(c.Content) {
				action = "unchanged"
			} else {
				action = "update"
			}
		}
		files = append(files, AIFilePreview{
			Path:   c.Path,
			Action: action,
			Lines:  countTotalLines(c.Content),
		})
	}
	return AIApplyPreview{Flow: flowName, Files: files}, nil
}

// ApplyAIResponse parses a web AI response and atomically writes created/updated files into the flow directory.
func (s *Service) ApplyAIResponse(flow, text string) (AIApplyResult, error) {
	flowDir, flowName, err := s.resolveSingleFlowDir(flow)
	if err != nil {
		return AIApplyResult{}, err
	}
	changes, err := ParseAIResponse(text)
	if err != nil {
		return AIApplyResult{}, err
	}
	res := AIApplyResult{Flow: flowName, Files: make([]string, 0, len(changes))}
	for _, c := range changes {
		target := resolveTargetPath(flowDir, c.Path)
		if raw, err := os.ReadFile(target); err == nil {
			if normalizeCompare(string(raw)) == normalizeCompare(c.Content) {
				res.Unchanged++
				continue
			}
			res.Updated++
		} else {
			res.Created++
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return AIApplyResult{}, err
		}
		if err := workspace.WriteFileAtomic(target, []byte(c.Content), 0o644); err != nil {
			return AIApplyResult{}, err
		}
		res.Files = append(res.Files, c.Path)
	}
	slices.Sort(res.Files)
	return res, nil
}
