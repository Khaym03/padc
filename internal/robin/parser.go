package robin

import (
	"fmt"
	"strings"
)

// ParsedScript represents a PAD Robin script split into preamble directives, Main body, and Subflows.
type ParsedScript struct {
	Raw       string           // Normalized LF full script
	Preamble  string           // @@ directives, IMPORT lines, @SENSITIVE, and @INPUT/@OUTPUT declarations
	Main      string           // Clean Main flow body (paste-ready into PAD Designer's Main tab)
	Arguments []ParsedArgument // Arguments parsed from @INPUT / @OUTPUT declarations in the preamble
	Subflows  []Subflow        // Extracted FUNCTION ... END FUNCTION blocks in original declaration order
}

// ParsedArgument represents an @INPUT or @OUTPUT variable parsed directly from Robin preamble directives.
type ParsedArgument struct {
	Name            string `json:"name"`
	FriendlyName    string `json:"friendly_name,omitempty"`
	Description     string `json:"description,omitempty"`
	Direction       string `json:"direction"` // "Input" or "Output"
	DataType        string `json:"data_type"`
	IsOptional      bool   `json:"is_optional"`
	HasDefaultValue bool   `json:"has_default_value"`
	DefaultValue    string `json:"default_value,omitempty"`
}

// Subflow represents a single PAD subflow parsed from a FUNCTION ... END FUNCTION block.
type Subflow struct {
	Name         string   `json:"name"`
	Signature    string   `json:"signature"`
	IsGlobal     bool     `json:"is_global"`
	InputParams  []string `json:"input_params,omitempty"`
	OutputParams []string `json:"output_params,omitempty"`
	Body         string   `json:"-"` // Dedented, paste-ready Robin actions inside the subflow
	StartLine    int      `json:"start_line"`
	EndLine      int      `json:"end_line"`
	LineCount    int      `json:"line_count"`
}

type quoteState int

const (
	quoteNone quoteState = iota
	quoteSingle
	quoteTripleSingle
)

// Parse splits a raw PAD Robin script into Preamble, Main body, and individual Subflows.
// It tracks single-quoted and triple-quoted ($”'...”') multiline string literals so
// keywords or braces inside string literals never corrupt boundaries or indentation.
func Parse(raw string) ParsedScript {
	normalized := normalizeNewlines(strings.TrimPrefix(raw, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	// Track quote state at the start of every line so we know which lines are string continuations.
	lineStartsInString := make([]bool, len(lines))
	lineEndsInString := make([]bool, len(lines))
	state := quoteNone
	for i, line := range lines {
		lineStartsInString[i] = state != quoteNone
		state = scanLineQuoteState(line, state)
		lineEndsInString[i] = state != quoteNone
	}

	// Step 1: Identify preamble lines at the top of the script (before the first Main action or FUNCTION).
	// Preamble includes blank lines, @@ directives, IMPORT statements, @SENSITIVE, and potentially multi-line
	// @INPUT / @OUTPUT declarations.
	preambleEnd := 0
	inBraceDecl := false
	braceDepth := 0

	for i := range lines {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if inBraceDecl {
			braceDepth += countBracesOutsideStrings(line, boolToQuoteState(lineStartsInString[i], lines, i))
			preambleEnd = i + 1
			if braceDepth <= 0 && !lineEndsInString[i] {
				inBraceDecl = false
				braceDepth = 0
			}
			continue
		}

		if trimmed == "" {
			preambleEnd = i + 1
			continue
		}
		if strings.HasPrefix(trimmed, "@@") ||
			strings.HasPrefix(trimmed, "IMPORT ") ||
			strings.HasPrefix(trimmed, "@SENSITIVE:") {
			preambleEnd = i + 1
			continue
		}
		if strings.HasPrefix(trimmed, "@INPUT ") || strings.HasPrefix(trimmed, "@OUTPUT ") {
			preambleEnd = i + 1
			depth := countBracesOutsideStrings(line, quoteNone)
			if depth > 0 || lineEndsInString[i] {
				inBraceDecl = true
				braceDepth = depth
			}
			continue
		}
		break
	}

	// Step 2: Walk from preambleEnd onwards to separate Main lines and FUNCTION ... END FUNCTION blocks.
	var mainLines []string
	var subflows []Subflow

	inFunc := false
	var curSub Subflow
	var curBodyLines []string
	var curBodyInString []bool

	for i := preambleEnd; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		startsInStr := lineStartsInString[i]

		if !inFunc {
			if !startsInStr && isTopLevelFunctionStart(line) {
				inFunc = true
				curSub = parseFunctionHeader(trimmed, i+1)
				curBodyLines = nil
				curBodyInString = nil
				continue
			}
			mainLines = append(mainLines, line)
		} else {
			if !startsInStr && isTopLevelEndFunction(line) {
				curSub.EndLine = i + 1
				curSub.Body = dedentSubflowBody(curBodyLines, curBodyInString)
				curSub.LineCount = countNonEmptyLines(curSub.Body)
				subflows = append(subflows, curSub)
				inFunc = false
				continue
			}
			curBodyLines = append(curBodyLines, line)
			curBodyInString = append(curBodyInString, startsInStr)
		}
	}

	// Defensive fallback if an unclosed FUNCTION block exists at EOF.
	if inFunc {
		curSub.EndLine = len(lines)
		curSub.Body = dedentSubflowBody(curBodyLines, curBodyInString)
		curSub.LineCount = countNonEmptyLines(curSub.Body)
		subflows = append(subflows, curSub)
	}

	preamble := strings.TrimRight(strings.Join(lines[:preambleEnd], "\n"), "\n")
	mainBody := trimBlankEdgeLines(mainLines)

	return ParsedScript{
		Raw:       normalized,
		Preamble:  preamble,
		Main:      mainBody,
		Arguments: parsePreambleArguments(lines[:preambleEnd]),
		Subflows:  subflows,
	}
}

// parsePreambleArguments extracts @INPUT and @OUTPUT declarations directly from Robin preamble lines.
// Example:
//
//	@INPUT InBCEnvOverride : { 'Description': '...', 'FriendlyName': 'InBCEnvOverride', 'Type': 'String', 'IsOptional': False, 'DefaultValue': '...' }
func parsePreambleArguments(lines []string) []ParsedArgument {
	var args []ParsedArgument
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		var dir, rest string
		switch {
		case strings.HasPrefix(trimmed, "@INPUT "):
			dir = "Input"
			rest = strings.TrimSpace(strings.TrimPrefix(trimmed, "@INPUT "))
		case strings.HasPrefix(trimmed, "@OUTPUT "):
			dir = "Output"
			rest = strings.TrimSpace(strings.TrimPrefix(trimmed, "@OUTPUT "))
		default:
			continue
		}

		// Accumulate full declaration block across lines until braces balance outside strings.
		var decl strings.Builder
		decl.WriteString(rest)
		st := scanLineQuoteState(rest, quoteNone)
		depth := countBracesOutsideStrings(rest, quoteNone)
		for (depth > 0 || st != quoteNone) && i+1 < len(lines) {
			i++
			next := lines[i]
			decl.WriteByte('\n')
			decl.WriteString(next)
			depth += countBracesOutsideStrings(next, st)
			st = scanLineQuoteState(next, st)
		}

		full := decl.String()
		before, after, ok := strings.Cut(full, ":")
		var name, body string
		if ok {
			name = strings.TrimSpace(before)
			body = strings.TrimSpace(after)
		} else {
			name = strings.Fields(full)[0]
		}
		if name == "" {
			continue
		}

		props := parseRobinDictSimple(body)
		dataType := props["Type"]
		switch strings.ToLower(dataType) {
		case "", "any":
			dataType = "Any"
		case "string":
			dataType = "Text"
		case "numeric", "number", "int", "integer", "float", "double":
			dataType = "Number"
		case "boolean", "bool":
			dataType = "Boolean"
		}

		defVal, hasDefKey := props["DefaultValue"]
		hasDefault := hasDefKey && strings.TrimSpace(defVal) != "" && !strings.EqualFold(strings.TrimSpace(defVal), "null")
		if !hasDefault {
			defVal = ""
		}

		args = append(args, ParsedArgument{
			Name:            name,
			FriendlyName:    props["FriendlyName"],
			Description:     props["Description"],
			Direction:       dir,
			DataType:        dataType,
			IsOptional:      strings.EqualFold(props["IsOptional"], "true"),
			HasDefaultValue: hasDefault,
			DefaultValue:    defVal,
		})
	}
	return args
}

// parseRobinDictSimple extracts top-level 'Key': 'Value' / 'Key': True|False entries from a Robin { ... } object.
func parseRobinDictSimple(s string) map[string]string {
	out := make(map[string]string)
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") {
		return out
	}
	i := 1
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == ',') {
			i++
		}
		if i >= len(s) || s[i] == '}' {
			break
		}
		if s[i] != '\'' {
			i++
			continue
		}
		key, next := readRobinString(s, i)
		i = next
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || s[i] != ':' {
			continue
		}
		i++ // skip ':'
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '\'' || (s[i] == '$' && i+3 < len(s) && s[i+1:i+4] == "'''") {
			if s[i] == '$' {
				i++
			}
			val, after := readRobinString(s, i)
			out[key] = val
			i = after
		} else {
			start := i
			for i < len(s) && s[i] != ',' && s[i] != '}' && s[i] != '\n' {
				i++
			}
			out[key] = strings.TrimSpace(s[start:i])
		}
	}
	return out
}

func readRobinString(s string, start int) (string, int) {
	if start+2 < len(s) && s[start:start+3] == "'''" {
		i := start + 3
		for i+2 < len(s) {
			if s[i:i+3] == "'''" && (i+3 >= len(s) || s[i+3] != '\'') {
				return s[start+3 : i], i + 3
			}
			i++
		}
		return s[start+3:], len(s)
	}
	if start >= len(s) || s[start] != '\'' {
		return "", start
	}
	var b strings.Builder
	i := start + 1
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if s[i] == '\'' {
			if i+1 < len(s) && s[i+1] == '\'' {
				b.WriteByte('\'')
				i += 2
				continue
			}
			return b.String(), i + 1
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), len(s)
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func isTopLevelFunctionStart(line string) bool {
	if !strings.HasPrefix(line, "FUNCTION ") && !strings.HasPrefix(line, "FUNCTION\t") {
		return false
	}
	return len(strings.TrimSpace(line)) > len("FUNCTION")
}

func isTopLevelEndFunction(line string) bool {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return false
	}
	return strings.TrimSpace(line) == "END FUNCTION"
}

// parseFunctionHeader parses signatures such as:
//   - FUNCTION Variables GLOBAL
//   - FUNCTION 'Procesar Dynamics' GLOBAL
//   - FUNCTION RET_Clientes Arg1, Arg2, OUTPUT Out1, OUTPUT Out2
//   - FUNCTION 'My Subflow' Arg1, OUTPUT Out1
func parseFunctionHeader(sig string, startLine int) Subflow {
	sub := Subflow{
		Signature: sig,
		StartLine: startLine,
	}

	rest := strings.TrimSpace(strings.TrimPrefix(sig, "FUNCTION"))
	if rest == "" {
		sub.Name = fmt.Sprintf("Subflow_%d", startLine)
		return sub
	}

	var name string
	var tail string
	if strings.HasPrefix(rest, "'") {
		// Quoted subflow name: 'Procesar Dynamics'
		idx := 1
		var b strings.Builder
		for idx < len(rest) {
			if rest[idx] == '\\' && idx+1 < len(rest) {
				b.WriteByte(rest[idx+1])
				idx += 2
				continue
			}
			if rest[idx] == '\'' {
				if idx+1 < len(rest) && rest[idx+1] == '\'' {
					b.WriteByte('\'')
					idx += 2
					continue
				}
				idx++
				break
			}
			b.WriteByte(rest[idx])
			idx++
		}
		name = b.String()
		tail = strings.TrimSpace(rest[idx:])
	} else {
		fields := strings.Fields(rest)
		name = fields[0]
		tail = strings.TrimSpace(strings.TrimPrefix(rest, name))
	}

	sub.Name = name
	if tail == "" {
		return sub
	}
	if strings.EqualFold(tail, "GLOBAL") {
		sub.IsGlobal = true
		return sub
	}

	// Parse comma-separated parameter list (e.g. "Arg1, Arg2, OUTPUT Out1").
	parts := strings.SplitSeq(tail, ",")
	for p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		if strings.EqualFold(tok, "GLOBAL") {
			sub.IsGlobal = true
			continue
		}
		if strings.HasPrefix(strings.ToUpper(tok), "OUTPUT ") {
			paramName := strings.TrimSpace(tok[len("OUTPUT "):])
			if paramName != "" {
				sub.OutputParams = append(sub.OutputParams, paramName)
			}
		} else {
			sub.InputParams = append(sub.InputParams, tok)
		}
	}

	return sub
}

// dedentSubflowBody strips one level of PAD's standard 4-space FUNCTION indentation
// from lines that are not continuations of a multiline string literal, and removes
// leading subflow-level @SENSITIVE: directives that PAD Designer rejects on clipboard paste.
func dedentSubflowBody(lines []string, startsInString []bool) string {
	out := make([]string, 0, len(lines))
	leading := true
	for i, line := range lines {
		if i < len(startsInString) && startsInString[i] {
			// Continuation inside $'''...''' — never alter string contents.
			leading = false
			out = append(out, line)
			continue
		}
		var dedented string
		switch {
		case strings.HasPrefix(line, "    "):
			dedented = line[4:]
		case strings.HasPrefix(line, "\t"):
			dedented = line[1:]
		default:
			dedented = line
		}
		if leading {
			trimmed := strings.TrimSpace(dedented)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "@SENSITIVE:") {
				continue
			}
			leading = false
		}
		out = append(out, dedented)
	}
	return trimBlankEdgeLines(out)
}

// TrimBlankEdges drops blank lines at both edges of s and ends it with a single newline,
// which is the form Parse returns for Main and subflow bodies.
func TrimBlankEdges(s string) string {
	return trimBlankEdgeLines(strings.Split(s, "\n"))
}

func trimBlankEdgeLines(lines []string) string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if start >= end {
		return ""
	}
	return strings.Join(lines[start:end], "\n") + "\n"
}

func countNonEmptyLines(s string) int {
	if strings.TrimSpace(s) == "" {
		return 0
	}
	count := 0
	for line := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// scanLineQuoteState advances Robin's string quoting state across one line.
func scanLineQuoteState(line string, state quoteState) quoteState {
	// Line comments only apply when not inside an active multiline string literal.
	if state == quoteNone && strings.HasPrefix(strings.TrimSpace(line), "#") {
		return quoteNone
	}

	for i := 0; i < len(line); {
		switch state {
		case quoteNone:
			if i+2 < len(line) && line[i] == '\'' && line[i+1] == '\'' && line[i+2] == '\'' {
				state = quoteTripleSingle
				i += 3
				continue
			}
			if line[i] == '\'' {
				state = quoteSingle
				i++
				continue
			}
			i++

		case quoteTripleSingle:
			if i+2 < len(line) && line[i] == '\'' && line[i+1] == '\'' && line[i+2] == '\'' {
				// If 4+ consecutive quotes appear (e.g., content ending with ' right before closing '''),
				// consume the leading literal quote first so the trailing ''' closes the literal.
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
		}
	}

	// Standard single-quoted Robin strings do not span lines; only triple-quoted literals do.
	if state == quoteSingle {
		return quoteNone
	}
	return state
}

func boolToQuoteState(startsInStr bool, lines []string, target int) quoteState {
	if !startsInStr {
		return quoteNone
	}
	st := quoteNone
	for i := range target {
		st = scanLineQuoteState(lines[i], st)
	}
	return st
}

func countBracesOutsideStrings(line string, state quoteState) int {
	delta := 0
	for i := 0; i < len(line); {
		switch state {
		case quoteNone:
			if i+2 < len(line) && line[i] == '\'' && line[i+1] == '\'' && line[i+2] == '\'' {
				state = quoteTripleSingle
				i += 3
				continue
			}
			if line[i] == '\'' {
				state = quoteSingle
				i++
				continue
			}
			if line[i] == '{' {
				delta++
			} else if line[i] == '}' {
				delta--
			}
			i++
		case quoteTripleSingle:
			if i+2 < len(line) && line[i] == '\'' && line[i+1] == '\'' && line[i+2] == '\'' {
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
		}
	}
	return delta
}
