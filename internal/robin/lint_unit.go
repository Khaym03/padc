package robin

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	reLintSetTarget    = regexp.MustCompile(`^SET\s+(.+?)\s+TO(?:\s|$)`)
	reLintAssignIdent  = regexp.MustCompile(`^(?:GLOBAL\.)?[A-Za-z_][A-Za-z0-9_]*$`)
	reLintOutputTarget = regexp.MustCompile(`=>\s*([^\s]+)`)
	reLintTripleStr    = regexp.MustCompile(`\$'''[^']*'''`)
	reLintSingleStr    = regexp.MustCompile(`'[^']*'`)
	reLintHttpHeaders  = regexp.MustCompile(`@'parameters/headers':\s*([^\s{]+)`)
)

// LintSeverity distinguishes blocking paste errors from informational warnings.
type LintSeverity string

const (
	SeverityError   LintSeverity = "error"
	SeverityWarning LintSeverity = "warning"
)

// LintIssue describes a syntax or paste-compatibility problem in a Robin subflow/Main snippet.
type LintIssue struct {
	Severity LintSeverity `json:"severity"`
	Line     int          `json:"line"`
	Message  string       `json:"message"`
}

func (i LintIssue) String() string {
	if i.Line > 0 {
		return fmt.Sprintf("[%s] línea %d: %s", i.Severity, i.Line, i.Message)
	}
	return fmt.Sprintf("[%s] %s", i.Severity, i.Message)
}

type blockEntry struct {
	kind string // "IF", "LOOP", "SWITCH", "BLOCK", "ON BLOCK ERROR", "ON ERROR", "REGION"
	line int
}

// LintUnit performs pre-flight syntax checks on a single pasteable unit (Main.robin or a subflow .robin)
// before sending it to the PAD clipboard.
func LintUnit(script string) []LintIssue {
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var issues []LintIssue
	issues = append(issues, lintTripleQuotedStrings(normalized)...)
	var blockStack []blockEntry
	var regionStack []blockEntry

	state := quoteNone
	tripleOpenLine := 0
	prevStmt := ""

	for idx, line := range lines {
		lineNum := idx + 1
		startsInStr := state != quoteNone
		prevState := state
		state = scanLineQuoteState(line, state)
		if prevState != quoteTripleSingle && state == quoteTripleSingle {
			tripleOpenLine = lineNum
		}

		if startsInStr {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Check for accidental full-script preamble headers or FUNCTION wrappers that PAD Designer rejects on paste.
		// Note: action-level connector annotations (@@connectionDisplayName, @@dataset, ...) and subflow-level @SENSITIVE: are valid.
		if strings.HasPrefix(trimmed, "@@ConnectionString:") ||
			strings.HasPrefix(trimmed, "@@Type:") ||
			strings.HasPrefix(trimmed, "@@DesktopType:") ||
			strings.HasPrefix(trimmed, "@@DisplayName:") ||
			strings.HasPrefix(trimmed, "IMPORT ") ||
			strings.HasPrefix(trimmed, "@INPUT ") ||
			strings.HasPrefix(trimmed, "@OUTPUT ") {
			issues = append(issues, LintIssue{
				Severity: SeverityError,
				Line:     lineNum,
				Message:  "contiene directiva de cabecera global (@@ConnectionString/@@Type/IMPORT/@INPUT/@OUTPUT) que no se puede pegar en una pestaña de PAD",
			})
			continue
		}

		if isTopLevelFunctionStart(line) || isTopLevelEndFunction(line) {
			issues = append(issues, LintIssue{
				Severity: SeverityError,
				Line:     lineNum,
				Message:  "contiene wrapper FUNCTION / END FUNCTION; PAD Designer solo acepta el cuerpo del subflow al pegar",
			})
			continue
		}

		// Skip action-level annotations and subflow metadata without clearing prevStmt.
		if strings.HasPrefix(trimmed, "@@") || strings.HasPrefix(trimmed, "@SENSITIVE:") {
			if strings.HasPrefix(trimmed, "@@'parameters/method':") || strings.HasPrefix(trimmed, "@@'parameters/uri':") {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  fmt.Sprintf("anotación %q no es emitida por PAD para SharePoint HttpRequest y puede bloquear el pegado; usa solo @@dataset y @@connectionDisplayName", firstToken(trimmed)),
				})
			}
			continue
		}

		// Strip leading DISABLE prefix so disabled control blocks remain balanced.
		stmt := trimmed
		if after, ok := strings.CutPrefix(stmt, "DISABLE "); ok {
			stmt = strings.TrimSpace(after)
		}

		inOnErrorBlock := len(blockStack) > 0 && (blockStack[len(blockStack)-1].kind == "ON ERROR" || blockStack[len(blockStack)-1].kind == "ON BLOCK ERROR")
		if inOnErrorBlock && stmt != "END" && !(blockStack[len(blockStack)-1].kind == "ON ERROR" && hasKeyword(stmt, "ON ERROR")) {
			if !isAllowedInOnError(stmt) {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  fmt.Sprintf("sentencia %q no permitida dentro de %s: PAD Designer solo admite SET, CALL, GOTO, THROW ERROR o CONTINUE en manejadores de error", firstToken(stmt), blockStack[len(blockStack)-1].kind),
				})
			}
		}

		switch {
		case hasKeyword(stmt, "IF"):
			blockStack = append(blockStack, blockEntry{kind: "IF", line: lineNum})
		case hasKeyword(stmt, "LOOP"):
			blockStack = append(blockStack, blockEntry{kind: "LOOP", line: lineNum})
		case hasKeyword(stmt, "SWITCH"):
			blockStack = append(blockStack, blockEntry{kind: "SWITCH", line: lineNum})
		case hasKeyword(stmt, "ON BLOCK ERROR"):
			blockStack = append(blockStack, blockEntry{kind: "ON BLOCK ERROR", line: lineNum})
		case hasKeyword(stmt, "BLOCK"):
			blockStack = append(blockStack, blockEntry{kind: "BLOCK", line: lineNum})
		case hasKeyword(stmt, "ON ERROR"):
			// Consecutive sibling ON ERROR clauses (e.g., ON ERROR REPEAT ... followed by ON ERROR)
			// share a single closing END.
			if len(blockStack) == 0 || blockStack[len(blockStack)-1].kind != "ON ERROR" {
				if !canAttachOnError(prevStmt) {
					prevLabel := firstToken(prevStmt)
					if prevLabel == "" {
						prevLabel = "(inicio del archivo)"
					}
					issues = append(issues, LintIssue{
						Severity: SeverityError,
						Line:     lineNum,
						Message:  fmt.Sprintf("ON ERROR no puede adjuntarse a %q: en PAD solo aplica a acciones de módulo o WAIT (...) FOR (para SET u otros bloques usa BLOCK + ON BLOCK ERROR)", prevLabel),
					})
				}
				blockStack = append(blockStack, blockEntry{kind: "ON ERROR", line: lineNum})
			}
		case stmt == "END":
			if len(blockStack) == 0 {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  "END sin bloque de apertura correspondiente (IF/LOOP/SWITCH/ON ERROR/BLOCK)",
				})
			} else {
				blockStack = blockStack[:len(blockStack)-1]
			}
		case hasKeyword(stmt, "**REGION") || hasKeyword(stmt, "REGION"):
			regionStack = append(regionStack, blockEntry{kind: "REGION", line: lineNum})
		case hasKeyword(stmt, "**ENDREGION") || hasKeyword(stmt, "ENDREGION"):
			if len(regionStack) == 0 {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  "ENDREGION sin REGION de apertura",
				})
			} else {
				regionStack = regionStack[:len(regionStack)-1]
			}
		}

		// Validate SET target (PAD Designer only accepts a plain variable identifier or GLOBAL.<Var>, never Obj['Key'] / Obj.Key).
		if m := reLintSetTarget.FindStringSubmatch(stmt); len(m) == 2 {
			target := strings.TrimSpace(m[1])
			if !reLintAssignIdent.MatchString(target) {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  fmt.Sprintf("destino inválido en SET %q: PAD Designer no admite indexación ni propiedades (Obj['Key'] / Obj.Key) en el lado izquierdo de SET; usa variables escalares y reconstruye el CustomObject con SET Obj TO { ... }", target),
				})
			}
		}

		// Validate action output targets (`=> Target`) and common PAD action parameter typos.
		strippedForParams := stripInlineRobinStrings(stmt)
		for _, m := range reLintOutputTarget.FindAllStringSubmatch(strippedForParams, -1) {
			target := strings.TrimSpace(m[1])
			if !reLintAssignIdent.MatchString(target) {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  fmt.Sprintf("destino inválido en salida `=> %s`: PAD Designer solo admite un nombre de variable simple (o GLOBAL.<Var>), no propiedades ni índices", target),
				})
			}
		}
		if strings.HasPrefix(stmt, "File.GetPathPart ") && strings.Contains(strippedForParams, "FileNameNoExtension=>") {
			issues = append(issues, LintIssue{
				Severity: SeverityError,
				Line:     lineNum,
				Message:  "parámetro inválido en File.GetPathPart: usa `FileNameWithoutExtension=>` (no `FileNameNoExtension=>`)",
			})
		}
		if strings.HasPrefix(stmt, "External.InvokeCloudConnector ") && strings.Contains(stmt, "OperationId: 'HttpRequest'") {
			if m := reLintHttpHeaders.FindStringSubmatch(stmt); len(m) == 2 {
				issues = append(issues, LintIssue{
					Severity: SeverityError,
					Line:     lineNum,
					Message:  fmt.Sprintf("en SharePoint HttpRequest, @'parameters/headers' debe ser un objeto literal inline `{ 'Accept': $'''...''' }` (no la variable %q), o PAD rechaza el pegado", m[1]),
				})
			}
		}

		prevStmt = stmt
	}

	if state == quoteTripleSingle {
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     tripleOpenLine,
			Message:  "literal multilínea ''' sin cierre",
		})
	}

	for _, b := range blockStack {
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     b.line,
			Message:  fmt.Sprintf("bloque %s abierto sin su END de cierre", b.kind),
		})
	}
	for _, r := range regionStack {
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     r.line,
			Message:  "REGION abierto sin ENDREGION de cierre",
		})
	}

	return issues
}

func hasKeyword(stmt, kw string) bool {
	if !strings.HasPrefix(stmt, kw) {
		return false
	}
	if len(stmt) == len(kw) {
		return true
	}
	next := stmt[len(kw)]
	return next == ' ' || next == '\t' || next == '('
}

func firstToken(stmt string) string {
	fields := strings.Fields(stmt)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// canAttachOnError returns true only for Robin statements that support inline `ON ERROR ... END` in PAD Designer:
// module actions (`Module.Action...`) and conditional waits (`WAIT (Module.Action...) FOR ...`).
func canAttachOnError(stmt string) bool {
	stmt = strings.TrimSpace(stmt)
	if stmt == "" {
		return false
	}
	if strings.HasPrefix(stmt, "WAIT (") {
		return true
	}
	tok := firstToken(stmt)
	if !strings.Contains(tok, ".") {
		return false
	}
	c := tok[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// isAllowedInOnError returns true for error-handler directives accepted by PAD Designer inside ON ERROR / ON BLOCK ERROR.
func isAllowedInOnError(stmt string) bool {
	return hasKeyword(stmt, "SET") ||
		hasKeyword(stmt, "CALL") ||
		hasKeyword(stmt, "GOTO") ||
		hasKeyword(stmt, "THROW") ||
		hasKeyword(stmt, "CONTINUE")
}

// stripInlineRobinStrings replaces single-line Robin string literals with empty placeholders
// so parameter/output regexes do not inspect text inside string values.
func stripInlineRobinStrings(stmt string) string {
	s := reLintTripleStr.ReplaceAllString(stmt, "STR")
	return reLintSingleStr.ReplaceAllString(s, "STR")
}

// lintTripleQuotedStrings scans single-line and multiline `$”'...”'` interpolated literals
// for unescaped literal single quotes (`'`) and unescaped or invalid `%...%` interpolations.
func lintTripleQuotedStrings(s string) []LintIssue {
	var issues []LintIssue
	reportedQuoteLine := make(map[int]bool)
	reportedPctLine := make(map[int]bool)

	addQuoteErr := func(line int) {
		if reportedQuoteLine[line] {
			return
		}
		reportedQuoteLine[line] = true
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     line,
			Message:  "comilla simple `'` sin escapar dentro de literal `$'''...'''` (fuera de `%...%`): en Robin debe escaparse como `\\'` (ej. `getbytitle(\\'%LibName%\\')`)",
		})
	}
	addUnclosedPctErr := func(line int) {
		if reportedPctLine[line] {
			return
		}
		reportedPctLine[line] = true
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     line,
			Message:  "signo `%` sin escapar dentro de literal `$'''...'''` (interpolación `%...%` sin cierre): un `%` literal (ej. `width=\\\"100%%\\\"` o `%%20`) debe duplicarse como `%%`",
		})
	}
	addInvalidPctErr := func(line int, expr string) {
		if reportedPctLine[line] {
			return
		}
		reportedPctLine[line] = true
		preview := strings.TrimSpace(expr)
		if utf8.RuneCountInString(preview) > 40 {
			r := []rune(preview)
			preview = string(r[:40]) + "..."
		}
		issues = append(issues, LintIssue{
			Severity: SeverityError,
			Line:     line,
			Message:  fmt.Sprintf("expresión de interpolación `%%...%%` inválida dentro de `$'''...'''` (posible `%%` literal sin escapar como `%%%%`, ej. `width=\\\"100%%%%\\\"`): %%%s%%", preview),
		})
	}

	n := len(s)
	lineNum := 1
	atLineStart := true

	for i := 0; i < n; {
		ch := s[i]
		if atLineStart {
			if ch == ' ' || ch == '\t' {
				i++
				continue
			}
			if ch == '#' {
				// Skip full-line comment outside triple-quoted strings.
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if ch != '\n' {
				atLineStart = false
			}
		}

		if ch == '\n' {
			lineNum++
			atLineStart = true
			i++
			continue
		}

		if ch == '$' && i+3 < n && s[i+1] == '\'' && s[i+2] == '\'' && s[i+3] == '\'' {
			i += 4
			inExpr := false
			inInnerQuote := false
			var innerQuoteChar byte
			exprStartIdx := 0
			exprStartLine := 0

			for i < n {
				c := s[i]
				if !inExpr {
					if c == '\\' && i+1 < n {
						if s[i+1] == '\n' {
							lineNum++
						}
						i += 2
						continue
					}
					if c == '\n' {
						lineNum++
						i++
						continue
					}
					if i+2 < n && c == '\'' && s[i+1] == '\'' && s[i+2] == '\'' {
						i += 3
						break
					}
					if c == '%' {
						if i+1 < n && s[i+1] == '%' {
							i += 2
							continue
						}
						inExpr = true
						inInnerQuote = false
						innerQuoteChar = 0
						exprStartIdx = i + 1
						exprStartLine = lineNum
						i++
						continue
					}
					if c == '\'' {
						addQuoteErr(lineNum)
					}
					i++
				} else {
					// PAD Robin forbids newlines inside `%...%` interpolations.
					if c == '\n' {
						addUnclosedPctErr(exprStartLine)
						inExpr = false
						inInnerQuote = false
						innerQuoteChar = 0
						lineNum++
						i++
						continue
					}
					if inInnerQuote {
						if c == '\\' && i+1 < n && s[i+1] != '\n' {
							i += 2
							continue
						}
						if c == innerQuoteChar {
							inInnerQuote = false
							innerQuoteChar = 0
						}
						i++
						continue
					}
					if i+2 < n && c == '\'' && s[i+1] == '\'' && s[i+2] == '\'' {
						addUnclosedPctErr(exprStartLine)
						inExpr = false
						i += 3
						break
					}
					if c == '\\' && i+1 < n && s[i+1] != '\n' {
						// Outer string escapes (e.g. \") inside %...% are not inner quote delimiters.
						i += 2
						continue
					}
					if c == '\'' || c == '"' {
						inInnerQuote = true
						innerQuoteChar = c
						i++
						continue
					}
					if c == '%' {
						expr := s[exprStartIdx:i]
						if isInvalidRobinInterpolationExpr(expr) {
							addInvalidPctErr(exprStartLine, expr)
						}
						inExpr = false
						i++
						continue
					}
					i++
				}
			}
			if inExpr {
				addUnclosedPctErr(exprStartLine)
			}
			atLineStart = false
			continue
		}

		// Skip regular single-quoted strings outside `$'''...'''` (do not span lines).
		if ch == '\'' {
			i++
			for i < n && s[i] != '\n' {
				if s[i] == '\\' && i+1 < n && s[i+1] != '\n' {
					i += 2
					continue
				}
				if s[i] == '\'' {
					if i+1 < n && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}

		i++
	}

	return issues
}

// isInvalidRobinInterpolationExpr conservatively detects `%...%` spans that are likely
// caused by unescaped literal `%` characters (e.g., `width="100%;height:50%;"`, `a%20b%20c`).
func isInvalidRobinInterpolationExpr(expr string) bool {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return true
	}

	first, _ := utf8.DecodeRuneInString(trimmed)
	isValidStart := unicode.IsLetter(first) || first == '_' || unicode.IsDigit(first) ||
		first == '\'' || first == '"' || first == '(' || first == '[' || first == '{' ||
		first == '+' || first == '-' || first == '$'
	if !isValidStart {
		return true
	}

	// Reject digit-prefixed tokens immediately followed by letters (e.g., URL `%20b%`, `%2Ffoo%`),
	// except valid scientific notation (e.g., `1e5`, `2.5E-3`).
	if unicode.IsDigit(first) {
		j := 0
		for j < len(trimmed) && trimmed[j] >= '0' && trimmed[j] <= '9' {
			j++
		}
		if j < len(trimmed) && trimmed[j] == '.' {
			j++
			for j < len(trimmed) && trimmed[j] >= '0' && trimmed[j] <= '9' {
				j++
			}
		}
		if j < len(trimmed) {
			r, _ := utf8.DecodeRuneInString(trimmed[j:])
			if unicode.IsLetter(r) {
				validSci := false
				if trimmed[j] == 'e' || trimmed[j] == 'E' {
					k := j + 1
					if k < len(trimmed) && (trimmed[k] == '+' || trimmed[k] == '-') {
						k++
					}
					if k < len(trimmed) && trimmed[k] >= '0' && trimmed[k] <= '9' {
						validSci = true
					}
				}
				if !validSci {
					return true
				}
			}
		}
	}

	// Scan outside inner quoted literals for characters/tokens invalid in PAD expressions.
	inQ := false
	var qChar byte
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if inQ {
			if c == '\\' && i+1 < len(trimmed) {
				i++
				continue
			}
			if c == qChar {
				inQ = false
				qChar = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			inQ = true
			qChar = c
			continue
		}
		if c == '\\' || c == ';' || c == '`' {
			return true
		}
		if c == '<' && i+1 < len(trimmed) && trimmed[i+1] == '/' {
			return true
		}
	}

	return false
}
