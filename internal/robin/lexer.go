package robin

import (
	"strings"
	"unicode"
)

// StringExpr captures a %...% interpolation expression inside a $”'...”' string.
type StringExpr struct {
	Line int
	Expr string
}

// ScannedStatement represents one logical Classic Robin statement produced by Scan.
type ScannedStatement struct {
	Line    int
	Bare    string // Statement text with $'''...''' literals replaced by ""
	Exprs   []StringExpr
	Comment bool
}

// ScanResult holds all statements and lexical diagnostics extracted from a Robin script.
type ScanResult struct {
	Statements  []ScannedStatement
	Diagnostics []Diagnostic
	RawLines    []string
}

// Scan tokenizes Classic Robin text into logical statements while detecting string-level
// silent-rejection errors (ported from JoeG592/pad-robin-action-kb check-flows.js).
func Scan(text string) ScanResult {
	normalized := normalizeNewlines(strings.TrimPrefix(text, "\uFEFF"))
	rawLines := strings.Split(normalized, "\n")

	var res ScanResult
	res.RawLines = rawLines

	line := 1
	i := 0
	var cur *ScannedStatement
	var curBare strings.Builder

	addErr := func(ln int, rule, msg, sugg string) {
		res.Diagnostics = append(res.Diagnostics, Diagnostic{
			Layer:      LayerSyntax,
			Severity:   SeverityError,
			Line:       ln,
			Rule:       rule,
			Message:    msg,
			Suggestion: sugg,
		})
	}
	start := func() {
		if cur == nil {
			cur = &ScannedStatement{Line: line}
			curBare.Reset()
		}
	}
	finish := func() {
		if cur != nil {
			bare := strings.TrimSpace(curBare.String())
			if bare != "" {
				cur.Bare = bare
				res.Statements = append(res.Statements, *cur)
			}
		}
		cur = nil
		curBare.Reset()
	}
	atLineStart := func() bool {
		return cur == nil || strings.TrimSpace(curBare.String()) == ""
	}

	for i < len(text) {
		c := text[i]
		if c == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			i++
			continue
		}
		if c == '\n' || c == '\r' {
			finish()
			line++
			i++
			continue
		}

		if atLineStart() {
			rest := strings.TrimLeft(text[i:], " \t")
			skip := len(text) - i - len(rest)
			if strings.HasPrefix(rest, "# [ControlRepository]") {
				break
			}
			if strings.HasPrefix(rest, "/#") {
				endOff := strings.Index(text[i+skip+2:], "#/")
				stop := len(text)
				if endOff >= 0 {
					stop = i + skip + 2 + endOff + 2
				}
				res.Statements = append(res.Statements, ScannedStatement{
					Line:    line,
					Bare:    "#",
					Comment: true,
				})
				line += strings.Count(text[i:stop], "\n")
				i = stop
				continue
			}
			if strings.HasPrefix(rest, "#") {
				res.Statements = append(res.Statements, ScannedStatement{
					Line:    line,
					Bare:    "#",
					Comment: true,
				})
				nl := strings.IndexByte(text[i:], '\n')
				if nl < 0 {
					i = len(text)
				} else {
					i += nl
				}
				continue
			}
		}

		if c == '#' && cur != nil && curBare.Len() > 0 {
			s := curBare.String()
			if s[len(s)-1] == ' ' || s[len(s)-1] == '\t' {
				nl := strings.IndexByte(text[i:], '\n')
				if nl < 0 {
					i = len(text)
				} else {
					i += nl
				}
				continue
			}
		}

		if strings.HasPrefix(text[i:], "$'''") {
			start()
			sLine := line
			i += 4
			closed := false
			for i < len(text) {
				d := text[i]
				if d == '\n' {
					line++
					i++
					continue
				}
				if d == '\\' {
					if i+1 < len(text) && text[i+1] == '%' {
						addErr(line, "backslash-percent",
							"backslash before % in a string drops the paste for \\%Var% and loses the % otherwise",
							`write \\%Var% for a path, or %% for a literal percent sign`)
						// Skip rest of \%Var% so it is reported once.
						j := i + 2
						if j < len(text) && isIdentStart(rune(text[j])) {
							j++
							for j < len(text) {
								ch := text[j]
								if isIdentCont(rune(ch)) || ch == '.' || ch == '[' || ch == ']' || ch == '\'' {
									j++
									continue
								}
								break
							}
							if j < len(text) && text[j] == '%' {
								j++
							}
							i = j
						} else {
							i += 2
						}
						continue
					}
					if i+1 < len(text) {
						i += 2
					} else {
						i++
					}
					continue
				}
				if strings.HasPrefix(text[i:], "''''") {
					addErr(line, "trailing-apostrophe",
						"a string cannot end with an unescaped apostrophe (drops the whole paste)",
						`escape it as \'`)
					i += 4
					closed = true
					break
				}
				if strings.HasPrefix(text[i:], "'''") {
					i += 3
					closed = true
					break
				}
				if d == '\'' {
					addErr(line, "unescaped-apostrophe",
						"unescaped apostrophe inside $'''...''' drops the whole paste",
						`escape it as \'`)
					i++
					continue
				}
				if d == '%' {
					if i+1 < len(text) && text[i+1] == '%' {
						i += 2
						continue
					}
					j := i + 1
					inQ := false
					for j < len(text) && !(text[j] == '%' && !inQ) && !(!inQ && strings.HasPrefix(text[j:], "'''")) {
						if text[j] == '\'' {
							inQ = !inQ
						}
						j++
					}
					if j >= len(text) || text[j] != '%' {
						addErr(line, "lone-percent",
							"lone % inside a string drops the whole paste",
							"write %% for a literal percent sign")
						i++
						continue
					}
					cur.Exprs = append(cur.Exprs, StringExpr{
						Line: line,
						Expr: text[i+1 : j],
					})
					i = j + 1
					continue
				}
				i++
			}
			if !closed {
				addErr(sLine, "unclosed-string",
					"string literal never closes (a trailing backslash before ''' escapes the quote)",
					`write \\''' to end a string with a backslash`)
			}
			curBare.WriteString(`""`)
			continue
		}

		start()
		curBare.WriteByte(c)
		i++
	}
	finish()

	return res
}

// ParsedAction represents the action id, named input arguments, and output assignments of a Robin action statement.
type ParsedAction struct {
	ID      string
	Args    []ActionArg
	Outputs []ActionOutput
}

// ActionArg represents a single `Name: Value` input argument.
type ActionArg struct {
	Name  string
	Value string
}

// ActionOutput represents a single `Name=> Var` output assignment.
type ActionOutput struct {
	Name string
	Var  string
}

// ParseAction decomposes a single Robin action statement (already stripped of $”'...”' literals).
func ParseAction(s string) ParsedAction {
	t := strings.TrimSpace(s)
	t = unwrapActionWrapper(t)

	idEnd := strings.IndexAny(t, " \t")
	if idEnd < 0 {
		return ParsedAction{ID: t}
	}
	id := t[:idEnd]
	rest := t[idEnd:]

	// First scan `Name=> Var` outputs outside single quotes.
	type span struct {
		start int
		end   int
	}
	var outSpans []span
	var outputs []ActionOutput

	inQ := false
	for i := 0; i < len(rest); i++ {
		if inQ {
			if rest[i] == '\\' && i+1 < len(rest) {
				i++
				continue
			}
			if rest[i] == '\'' {
				if i+1 < len(rest) && rest[i+1] == '\'' {
					i++
					continue
				}
				inQ = false
			}
			continue
		}
		if rest[i] == '\'' {
			inQ = true
			continue
		}
		if i+1 < len(rest) && rest[i] == '=' && rest[i+1] == '>' {
			// Scan backward for output name token.
			nsEnd := i
			if nsEnd > 0 && (rest[nsEnd-1] == ' ' || rest[nsEnd-1] == '\t') {
				nsEnd--
			}
			nsStart := nsEnd
			for nsStart > 0 && isASCIIWord(rest[nsStart-1]) {
				nsStart--
			}
			if nsStart < nsEnd {
				spanStart := nsStart
				if spanStart > 0 && rest[spanStart-1] == '@' {
					spanStart--
				}
				if spanStart == 0 || rest[spanStart-1] == ' ' || rest[spanStart-1] == '\t' {
					// Scan forward for target var token.
					vsStart := i + 2
					if vsStart < len(rest) && (rest[vsStart] == ' ' || rest[vsStart] == '\t') {
						vsStart++
					}
					vsEnd := vsStart
					for vsEnd < len(rest) && isASCIIWord(rest[vsEnd]) {
						vsEnd++
					}
					if vsEnd > vsStart {
						outputs = append(outputs, ActionOutput{
							Name: rest[nsStart:nsEnd],
							Var:  rest[vsStart:vsEnd],
						})
						outSpans = append(outSpans, span{start: spanStart, end: vsEnd})
						i = vsEnd - 1
					}
				}
			}
		}
	}

	// Build copy of rest with output spans blanked out.
	var noOutBuf strings.Builder
	cursor := 0
	for _, sp := range outSpans {
		noOutBuf.WriteString(rest[cursor:sp.start])
		noOutBuf.WriteByte(' ')
		cursor = sp.end
	}
	noOutBuf.WriteString(rest[cursor:])
	noOut := noOutBuf.String()

	// Find `Name:` argument markers outside single quotes and brackets.
	type mark struct {
		start int
		end   int
		name  string
	}
	var marks []mark
	inQ = false
	bracketDepth := 0
	braceDepth := 0
	for i := 0; i < len(noOut); i++ {
		ch := noOut[i]
		if inQ {
			if ch == '\\' && i+1 < len(noOut) {
				i++
				continue
			}
			if ch == '\'' {
				if i+1 < len(noOut) && noOut[i+1] == '\'' {
					i++
					continue
				}
				inQ = false
			}
			continue
		}
		if ch == '\'' {
			inQ = true
			continue
		}
		switch ch {
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case ':':
			if bracketDepth != 0 || braceDepth != 0 {
				continue
			}
			// Check optional single space before ':' and non-whitespace after ':'.
			nsEnd := i
			if nsEnd > 0 && (noOut[nsEnd-1] == ' ' || noOut[nsEnd-1] == '\t') {
				nsEnd--
			}
			nsStart := nsEnd
			for nsStart > 0 && isASCIIWord(noOut[nsStart-1]) {
				nsStart--
			}
			if nsStart == nsEnd {
				continue
			}
			markStart := nsStart
			if markStart > 0 && noOut[markStart-1] == '@' {
				markStart--
			}
			if markStart > 0 && noOut[markStart-1] != ' ' && noOut[markStart-1] != '\t' {
				continue
			}
			valStart := i + 1
			if valStart < len(noOut) && (noOut[valStart] == ' ' || noOut[valStart] == '\t') {
				valStart++
			}
			if valStart >= len(noOut) || noOut[valStart] == ' ' || noOut[valStart] == '\t' {
				continue
			}
			marks = append(marks, mark{
				start: markStart,
				end:   valStart,
				name:  noOut[nsStart:nsEnd],
			})
		}
	}

	args := make([]ActionArg, 0, len(marks))
	for idx, m := range marks {
		limit := len(noOut)
		if idx+1 < len(marks) {
			limit = marks[idx+1].start
		}
		args = append(args, ActionArg{
			Name:  m.name,
			Value: strings.TrimSpace(noOut[m.end:limit]),
		})
	}

	return ParsedAction{
		ID:      id,
		Args:    args,
		Outputs: outputs,
	}
}

func unwrapActionWrapper(s string) string {
	upper := strings.ToUpper(s)
	switch {
	case strings.HasPrefix(upper, "IF (") && strings.HasSuffix(upper, ") THEN"):
		return strings.TrimSpace(s[len("IF (") : len(s)-len(") THEN")])
	case strings.HasPrefix(upper, "LOOP WHILE (") && strings.HasSuffix(s, ")"):
		return strings.TrimSpace(s[len("LOOP WHILE (") : len(s)-1])
	case strings.HasPrefix(upper, "WAIT ("):
		if idx := findMatchingParen(s, len("WAIT (")-1); idx > 0 {
			return strings.TrimSpace(s[len("WAIT ("):idx])
		}
	}
	return s
}

func findMatchingParen(s string, openIdx int) int {
	depth := 0
	inQ := false
	for i := openIdx; i < len(s); i++ {
		if inQ {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inQ = false
			}
			continue
		}
		if s[i] == '\'' {
			inQ = true
			continue
		}
		if s[i] == '(' {
			depth++
		} else if s[i] == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isASCIIWord(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentCont(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
