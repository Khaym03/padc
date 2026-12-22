package robin

import (
	"fmt"
	"strings"
	"unicode"
)

// ControlRef represents an appmask['Screen'] or appmask['Screen']['Control'] reference in Robin code.
type ControlRef struct {
	Screen  string
	Control string // Empty for window/screen-only references like appmask['Window']
	Line    int
	Raw     string
}

// Key returns a canonical human-readable representation like appmask['Screen']['Control'].
func (r ControlRef) Key() string {
	if r.Control == "" {
		return fmt.Sprintf("appmask['%s']", r.Screen)
	}
	return fmt.Sprintf("appmask['%s']['%s']", r.Screen, r.Control)
}

// ImageRef represents an imgrepo['Image'] or imgrepo['Folder']['Image'] reference in Robin code.
type ImageRef struct {
	Parts []string // [Image] or [Folder, ..., Image]
	Line  int
	Raw   string
}

// ConnectionUsage represents an External.InvokeCloudConnector reference in Robin code.
type ConnectionUsage struct {
	InternalID  string // Value of Connection: '<GUID>'
	ConnectorID string // Value of ConnectorId: '/providers/...'
	DisplayName string // Optional preceding @@connectionDisplayName: '...'
	Line        int
}

// Key returns a canonical human-readable representation like imgrepo['Image'].
func (r ImageRef) Key() string {
	var b strings.Builder
	b.WriteString("imgrepo")
	for _, p := range r.Parts {
		fmt.Fprintf(&b, "['%s']", p)
	}
	return b.String()
}

// ImportMetadata holds the @@ header properties PAD puts inside ControlRepositorySymbols[].ImportMetadata.
type ImportMetadata struct {
	DisplayName      string `json:"DisplayName"`
	ConnectionString string `json:"ConnectionString"`
	Type             string `json:"Type"`
	DesktopType      string `json:"DesktopType"`
}

// DefaultImportMetadata returns PAD's standard local computer metadata.
func DefaultImportMetadata() ImportMetadata {
	return ImportMetadata{
		DisplayName:      "Local computer",
		ConnectionString: "",
		Type:             "Local",
		DesktopType:      "local",
	}
}

// ParseImportMetadata extracts @@DisplayName, @@ConnectionString, @@Type, and @@DesktopType from a Robin script.
func ParseImportMetadata(raw string) ImportMetadata {
	meta := DefaultImportMetadata()
	normalized := normalizeNewlines(strings.TrimPrefix(raw, "\uFEFF"))
	for line := range strings.SplitSeq(normalized, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "@@") {
			break
		}
		key, val, ok := strings.Cut(t, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if strings.HasPrefix(val, "'") {
			unq, _ := readRobinString(val, 0)
			val = unq
		}
		switch strings.TrimSpace(key) {
		case "@@DisplayName":
			if val != "" {
				meta.DisplayName = val
			}
		case "@@ConnectionString":
			meta.ConnectionString = val
		case "@@Type":
			if val != "" {
				meta.Type = val
			}
		case "@@DesktopType":
			if val != "" {
				meta.DesktopType = val
			}
		}
	}
	return meta
}

// ExtractFlowNameDirective inspects leading # comment lines in Main (or full script) for an optional
// `# @flow: My Flow Name` directive so PADDebuggerTemp flows can carry their own name without manual aliases.
func ExtractFlowNameDirective(raw string) string {
	parsed := Parse(raw)
	checked := 0
	for line := range strings.SplitSeq(parsed.Main, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "#") {
			break
		}
		checked++
		if checked > 15 {
			break
		}
		comment := strings.TrimSpace(strings.TrimPrefix(t, "#"))
		lower := strings.ToLower(comment)
		for _, prefix := range []string{"@flow:", "@flow "} {
			if strings.HasPrefix(lower, prefix) {
				if name := strings.TrimSpace(comment[len(prefix):]); name != "" {
					return name
				}
			}
		}
	}
	return ""
}

// ExtractControlRefs finds all appmask['Screen'] and appmask['Screen']['Control'] references in Robin code,
// skipping comment lines and references inside multiline string literals.
func ExtractControlRefs(script string) []ControlRef {
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var refs []ControlRef
	state := quoteNone

	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if state == quoteNone && strings.HasPrefix(trimmed, "#") {
			continue
		}

		for i := 0; i < len(line); {
			switch state {
			case quoteTripleSingle:
				if i+2 < len(line) && line[i:i+3] == "'''" {
					if i+3 < len(line) && line[i+3] == '\'' {
						i++
						continue
					}
					state = quoteNone
					i += 3
					continue
				}
				i++

			case quoteSingle:
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				if line[i] == '\'' {
					if i+1 < len(line) && line[i+1] == '\'' {
						i += 2
						continue
					}
					state = quoteNone
					i++
					continue
				}
				i++

			case quoteNone:
				if i+2 < len(line) && line[i:i+3] == "'''" {
					state = quoteTripleSingle
					i += 3
					continue
				}
				if line[i] == '\'' {
					state = quoteSingle
					i++
					continue
				}
				if strings.HasPrefix(line[i:], "appmask[") && (i == 0 || !isIdentChar(rune(line[i-1]))) {
					parts, end, ok := readBracketStringChain(line, i+len("appmask"))
					if ok && len(parts) >= 1 {
						ref := ControlRef{
							Screen: parts[0],
							Line:   lineNum,
							Raw:    line[i:end],
						}
						if len(parts) >= 2 {
							ref.Control = parts[1]
						}
						refs = append(refs, ref)
						i = end
						continue
					}
				}
				i++
			}
		}

		if state == quoteSingle {
			state = quoteNone
		}
	}

	return refs
}

// ExtractImageRefs finds all imgrepo['Image'] / imgrepo['Folder']['Image'] references in Robin code.
func ExtractImageRefs(script string) []ImageRef {
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var refs []ImageRef
	state := quoteNone

	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if state == quoteNone && strings.HasPrefix(trimmed, "#") {
			continue
		}

		for i := 0; i < len(line); {
			switch state {
			case quoteTripleSingle:
				if i+2 < len(line) && line[i:i+3] == "'''" {
					if i+3 < len(line) && line[i+3] == '\'' {
						i++
						continue
					}
					state = quoteNone
					i += 3
					continue
				}
				i++
			case quoteSingle:
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				if line[i] == '\'' {
					if i+1 < len(line) && line[i+1] == '\'' {
						i += 2
						continue
					}
					state = quoteNone
					i++
					continue
				}
				i++
			case quoteNone:
				if i+2 < len(line) && line[i:i+3] == "'''" {
					state = quoteTripleSingle
					i += 3
					continue
				}
				if line[i] == '\'' {
					state = quoteSingle
					i++
					continue
				}
				if strings.HasPrefix(line[i:], "imgrepo[") && (i == 0 || !isIdentChar(rune(line[i-1]))) {
					parts, end, ok := readBracketStringChain(line, i+len("imgrepo"))
					if ok && len(parts) >= 1 {
						refs = append(refs, ImageRef{
							Parts: parts,
							Line:  lineNum,
							Raw:   line[i:end],
						})
						i = end
						continue
					}
				}
				i++
			}
		}

		if state == quoteSingle {
			state = quoteNone
		}
	}

	return refs
}

// readBracketStringChain parses one or more consecutive ['...'] indexers starting at pos.
func readBracketStringChain(line string, pos int) ([]string, int, bool) {
	var parts []string
	i := pos
	for i < len(line) && line[i] == '[' {
		j := i + 1
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		if j >= len(line) || line[j] != '\'' {
			break
		}
		val, afterStr := readRobinString(line, j)
		for afterStr < len(line) && (line[afterStr] == ' ' || line[afterStr] == '\t') {
			afterStr++
		}
		if afterStr >= len(line) || line[afterStr] != ']' {
			return nil, pos, false
		}
		parts = append(parts, val)
		i = afterStr + 1
	}
	return parts, i, len(parts) > 0
}

func isIdentChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// ExtractConnectionUsages finds all External.InvokeCloudConnector actions and extracts their
// Connection GUID (InternalId), ConnectorId, and optional preceding @@connectionDisplayName.
func ExtractConnectionUsages(script string) []ConnectionUsage {
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var usages []ConnectionUsage
	state := quoteNone
	lastDisplayName := ""

	for idx, line := range lines {
		lineNum := idx + 1
		startsInStr := state != quoteNone
		state = scanLineQuoteState(line, state)
		if startsInStr {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "@@connectionDisplayName:"); ok {
			val := strings.TrimSpace(after)
			if strings.HasPrefix(val, "'") {
				lastDisplayName, _ = readRobinString(val, 0)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "@@") {
			continue
		}

		stmt := trimmed
		if after, ok := strings.CutPrefix(stmt, "DISABLE "); ok {
			stmt = strings.TrimSpace(after)
		}
		if strings.HasPrefix(stmt, "External.InvokeCloudConnector ") {
			connID := extractNamedQuotedParam(stmt, "Connection:")
			connectorID := extractNamedQuotedParam(stmt, "ConnectorId:")
			if connID != "" {
				usages = append(usages, ConnectionUsage{
					InternalID:  connID,
					ConnectorID: connectorID,
					DisplayName: lastDisplayName,
					Line:        lineNum,
				})
			}
		}
		lastDisplayName = ""
	}

	return usages
}

func extractNamedQuotedParam(line, paramPrefix string) string {
	_, after, ok := strings.Cut(line, paramPrefix)
	if !ok {
		return ""
	}
	rest := strings.TrimSpace(after)
	if strings.HasPrefix(rest, "$'''") {
		val, _ := readRobinString(rest, 1)
		return val
	}
	if strings.HasPrefix(rest, "'") {
		val, _ := readRobinString(rest, 0)
		return val
	}
	return ""
}
