package robin

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var padKeywords = map[string]struct{}{
	"from": {}, "to": {}, "step": {}, "end": {}, "in": {}, "then": {},
	"loop": {}, "if": {}, "set": {}, "else": {}, "not": {}, "and": {},
	"or": {}, "mod": {}, "wait": {}, "call": {}, "exit": {}, "label": {},
	"next": {}, "foreach": {}, "function": {}, "case": {}, "default": {},
	"switch": {}, "block": {}, "error": {}, "on": {}, "true": {}, "false": {},
	"global": {}, "disable": {}, "while": {}, "goto": {}, "throw": {},
}

var notVars = map[string]struct{}{
	"and": {}, "or": {}, "not": {}, "mod": {}, "true": {}, "false": {},
	"appmask": {}, "imgrepo": {}, "_": {},
}

var (
	reDisablePrefix   = regexp.MustCompile(`(?i)^DISABLE\s+`)
	reTwoStmtsSet     = regexp.MustCompile(`(?i)\S\s+SET\s+\w+\s+TO\s`)
	reSetUnicode      = regexp.MustCompile(`(?i)^SET\s+([\p{L}_][\p{L}\p{N}_]*)\s+TO\b`)
	reSetRaw          = regexp.MustCompile(`(?i)^SET\s+(\S+)\s+TO\b`)
	reLoopForeachUni  = regexp.MustCompile(`(?i)^LOOP\s+FOREACH\s+([\p{L}_][\p{L}\p{N}_]*)\s+IN\b`)
	reLoopForeachRaw  = regexp.MustCompile(`(?i)^LOOP\s+FOREACH\s+(\w+)\s+IN\b`)
	reLoopFromUni     = regexp.MustCompile(`(?i)^LOOP\s+([\p{L}_][\p{L}\p{N}_]*)\s+FROM\b`)
	reLoopFromRaw     = regexp.MustCompile(`(?i)^LOOP\s+(\w+)\s+FROM\b`)
	reOutArrowUni     = regexp.MustCompile(`=>\s*([\p{L}_][\p{L}\p{N}_]*)`)
	reErrorArrow      = regexp.MustCompile(`(?i)^ERROR\s*=>\s*(\w+)`)
	reActionIDHead    = regexp.MustCompile(`^([A-Za-z]\w*)\.\w+`)
	reTripleDot       = regexp.MustCompile(`\b([A-Za-z]\w*)\.[A-Za-z]\w*\.\w+`)
	rePropAccess      = regexp.MustCompile(`\b([A-Za-z_]\w*(?:\[[^\]]*\])*)\.([A-Za-z_]\w*)`)
	reSingleQuotedLit = regexp.MustCompile(`'(?:\\.|[^'\\])*'`)
	reCaseOp          = regexp.MustCompile(`(?i)^CASE\s*(=|<>|>=|<=|>|<)`)
	reElseIfWrapped   = regexp.MustCompile(`(?i)^ELSE IF\s*\((.*)$`)
	reSimpleControl   = regexp.MustCompile(`(?i)^(ELSE|ELSE IF .* THEN|DEFAULT|NEXT LOOP|EXIT LOOP|EXIT\b.*|THROW ERROR\b.*|LABEL\s+(?:'(?:''|\\.|[^'\\])*'|[\p{L}\p{N}_]+)|GOTO\s+(?:'(?:''|\\.|[^'\\])*'|[\p{L}\p{N}_]+)|CALL\s+(?:'(?:''|\\.|[^'\\])*'|[\p{L}\p{N}_]+)(?:\s+.*)?)$`)
	reOnErrorNamed    = regexp.MustCompile(`(?i)^ON ERROR\s+([\p{L}_][\p{L}\p{N}_]*)\s*$`)
	reOnBlockErrAll   = regexp.MustCompile(`(?i)^ON BLOCK ERROR\s+all\s*$`)
	reOnBlockErrNamed = regexp.MustCompile(`(?i)^ON BLOCK ERROR\s+\S`)
	reUserDefErrCode  = regexp.MustCompile(`(?i)\bIsUserDefinedErrorCode:\s*True\b`)
	reRegionLegacy    = regexp.MustCompile(`(?i)^(END )?REGION\b`)
	reRegionValid     = regexp.MustCompile(`(?i)^\*\*(END)?REGION\b`)
	reWrappedCond     = regexp.MustCompile(`(?i)^(IF|WAIT|LOOP WHILE)\s*\((.*)\)(\s+THEN)?$`)
	reWrappedWaitFor  = regexp.MustCompile(`(?i)^(WAIT)\s*\((.*)\)\s+FOR\s+(.+)$`)
	reSimpleWait      = regexp.MustCompile(`(?i)^WAIT\s+(.+)$`)
	reElseIfCond      = regexp.MustCompile(`(?i)^ELSE IF\s+(.*)\s+THEN$`)
	reVarIdentOnly    = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)
	reUnaryNot        = regexp.MustCompile(`(?i)(?:^|[\s(])NOT(?:\s+|\()`)
)

// isPADKeyword reports whether name is a reserved PAD Robin keyword.
func isPADKeyword(name string) bool {
	_, ok := padKeywords[strings.ToLower(name)]
	return ok
}

// ExtractFlowVars collects all variable names defined in text (SET, LOOP, LOOP FOREACH, => outputs,
// and in-place Variables.* mutators with no outputs) so project-level checks share flow-wide scope.
func ExtractFlowVars(text string, catalog ActionCatalog) []string {
	scan := Scan(text)
	set := collectDefinedVars(scan.Statements, catalog, nil)
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}

func collectDefinedVars(stmts []ScannedStatement, catalog ActionCatalog, knownVars []string) map[string]struct{} {
	defined := make(map[string]struct{}, len(knownVars)+16)
	for _, v := range knownVars {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" {
			defined[v] = struct{}{}
		}
	}
	for _, st := range stmts {
		if st.Comment {
			continue
		}
		s := reDisablePrefix.ReplaceAllString(st.Bare, "")
		if m := reSetUnicode.FindStringSubmatch(s); m != nil {
			defined[strings.ToLower(m[1])] = struct{}{}
		} else if m := reLoopForeachUni.FindStringSubmatch(s); m != nil {
			defined[strings.ToLower(m[1])] = struct{}{}
		} else if m := reLoopFromUni.FindStringSubmatch(s); m != nil {
			defined[strings.ToLower(m[1])] = struct{}{}
		}
		for _, m := range reOutArrowUni.FindAllStringSubmatch(s, -1) {
			defined[strings.ToLower(m[1])] = struct{}{}
		}

		// In-place Variables.* actions with no outputs (AddItemToList, IncreaseVariable, ...)
		// implicitly create the target variable in PAD 2.72+.
		if catalog != nil {
			first, _, _ := strings.Cut(s, " ")
			if rec, ok := catalog.LookupAction(first); ok &&
				strings.EqualFold(rec.Module, "Variables") &&
				len(rec.OutputParams) == 0 {
				_, actionName, _ := strings.Cut(rec.ActionID, ".")
				isIncDec := strings.EqualFold(actionName, "IncreaseVariable") || strings.EqualFold(actionName, "DecreaseVariable")
				pa := ParseAction(s)
				for _, a := range pa.Args {
					for _, p := range rec.InputParams {
						if !strings.EqualFold(p.Name, a.Name) {
							continue
						}
						isMutated := strings.HasPrefix(p.Type, "List`1") ||
							strings.HasPrefix(p.Type, "DataTable") ||
							(isIncDec && p.Name == "Value")
						if isMutated && reVarIdentOnly.MatchString(a.Value) {
							defined[strings.ToLower(a.Value)] = struct{}{}
						}
					}
				}
			}
		}
	}
	return defined
}

// CheckUnit executes Layer 1 (SYNTAX) and Layer 2 (KB) validation on a Classic Robin snippet.
func CheckUnit(text string, catalog ActionCatalog, opts CheckOptions) CheckUnitResult {
	scan := Scan(text)
	var diags []Diagnostic

	snippetAt := func(line int) string {
		if line > 0 && line <= len(scan.RawLines) {
			return strings.TrimSpace(scan.RawLines[line-1])
		}
		return ""
	}
	add := func(layer Layer, line int, rule, msg, sugg string) {
		diags = append(diags, Diagnostic{
			Layer:      layer,
			Severity:   SeverityError,
			File:       opts.File,
			Unit:       opts.Unit,
			Line:       line,
			Rule:       rule,
			Message:    msg,
			Suggestion: sugg,
			Snippet:    snippetAt(line),
		})
	}

	for _, d := range scan.Diagnostics {
		d.File = opts.File
		d.Unit = opts.Unit
		d.Snippet = snippetAt(d.Line)
		diags = append(diags, d)
	}

	isKnownModule := func(mod string) bool {
		return catalog != nil && catalog.HasModule(mod)
	}
	isActionCall := func(s string) bool {
		m := reActionIDHead.FindStringSubmatch(s)
		return m != nil && isKnownModule(m[1])
	}
	stripEnums := func(src string) string {
		return reTripleDot.ReplaceAllStringFunc(src, func(match string) string {
			mod, _, _ := strings.Cut(match, ".")
			if isKnownModule(mod) {
				return " "
			}
			return match
		})
	}

	reservedIn := func(line int, src, where string) {
		cleaned := stripEnums(src)
		for _, m := range rePropAccess.FindAllStringSubmatch(cleaned, -1) {
			if isPADKeyword(m[2]) {
				add(LayerSyntax, line, "reserved-keyword-property",
					fmt.Sprintf("property %s.%s%s uses PAD keyword %q (drops the whole paste)", m[1], m[2], where, m[2]),
					fmt.Sprintf("write %s['%s']", m[1], m[2]))
			}
		}
	}

	varName := func(line int, name, kind string) {
		if len(name) > 0 && name[0] >= '0' && name[0] <= '9' {
			add(LayerSyntax, line, "variable-starts-with-digit",
				fmt.Sprintf("variable %q starts with a digit (drops the whole paste)", name),
				"prefix with a letter or underscore")
		} else if isPADKeyword(name) {
			add(LayerSyntax, line, "reserved-keyword-variable",
				fmt.Sprintf("%s %q is a PAD keyword (drops the whole paste)", kind, name),
				"choose a non-reserved variable name")
		}
	}

	checkUnaryNot := func(line int, expr string) {
		cleaned := strings.TrimSpace(reSingleQuotedLit.ReplaceAllString(expr, "''"))
		if reUnaryNot.MatchString(cleaned) {
			add(LayerSyntax, line, "unsupported-unary-not",
				"Classic Robin no soporta el operador unario NOT en expresiones",
				"usa comparación explícita (= False / <> True), una bandera booleana o De Morgan (AND/OR)")
		}
	}

	defined := collectDefinedVars(scan.Statements, catalog, opts.KnownVars)
	reported := make(map[string]struct{})

	usesIn := func(line int, src string) {
		t := reSingleQuotedLit.ReplaceAllString(src, "''")
		t = stripEnums(t)

		// Character scan replacing lookbehind/lookahead JS regex.
		for i := 0; i < len(t); {
			r, size := utf8.DecodeRuneInString(t[i:])
			if !isIdentStart(r) {
				i += size
				continue
			}
			// Check char before identifier: skip property access (.) or continuation.
			if i > 0 {
				pr, _ := utf8.DecodeLastRuneInString(t[:i])
				if pr == '.' || isIdentCont(pr) {
					i += size
					continue
				}
			}
			start := i
			i += size
			for i < len(t) {
				nr, ns := utf8.DecodeRuneInString(t[i:])
				if !isIdentCont(nr) {
					break
				}
				i += ns
			}
			name := t[start:i]

			// Skip function calls `Name(...)`.
			j := i
			for j < len(t) && (t[j] == ' ' || t[j] == '\t') {
				j++
			}
			if j < len(t) && t[j] == '(' {
				continue
			}

			low := strings.ToLower(name)
			if _, skip := notVars[low]; skip {
				continue
			}
			if _, ok := defined[low]; ok {
				continue
			}
			if _, dup := reported[low]; dup {
				continue
			}
			reported[low] = struct{}{}
			add(LayerSyntax, line, "undefined-variable",
				fmt.Sprintf("variable %q is used but never set in this script", name),
				fmt.Sprintf("initialize %s with SET %s TO ... or pass it as a flow input", name, name))
		}
	}

	var stack []string // "handler" | "block" | "other"
	pendingHandler := false
	var lastAction *ActionSpec
	type errGroup struct {
		rec        *ActionSpec
		sawDefault bool
	}
	var group *errGroup
	actionLines := 0

	for k, st := range scan.Statements {
		if st.Comment {
			continue
		}
		s := reDisablePrefix.ReplaceAllString(st.Bare, "")
		upper := strings.ToUpper(s)

		for _, x := range st.Exprs {
			reservedIn(st.Line, x.Expr, " inside a string")
			usesIn(st.Line, x.Expr)
		}

		if reTwoStmtsSet.MatchString(s) {
			add(LayerSyntax, st.Line, "two-statements-one-line",
				"two statements on one line drop the whole paste",
				"put each statement on its own line")
		}
		if strings.Contains(s, "%") && !(opts.AllowCloudConnectors && strings.HasPrefix(s, "@@")) {
			add(LayerSyntax, st.Line, "percent-outside-string",
				"%...% outside a string drops the whole paste",
				"write the expression without percent signs (e.g. SET X TO N + 1, IF N = 5)")
		}

		if strings.HasPrefix(s, "@@") {
			tok := s
			if idx := strings.IndexAny(tok, ": \t"); idx >= 0 {
				tok = tok[:idx]
			}
			tokLow := strings.ToLower(tok)
			if opts.AllowCloudConnectors {
				switch tokLow {
				case "@@connectionstring", "@@type", "@@desktoptype", "@@displayname":
					add(LayerSyntax, st.Line, "global-header-in-unit",
						fmt.Sprintf("global preamble directive %s cannot be pasted into a PAD Designer tab", tok),
						"remove global headers before pasting")
				case "@@'parameters/method'", "@@'parameters/uri'":
					add(LayerSyntax, st.Line, "unsupported-sharepoint-annotation",
						fmt.Sprintf("annotation %s may block pasting SharePoint HttpRequest", tok),
						"use only @@dataset and @@connectionDisplayName")
				}
			} else if tokLow != "@@copilotgeneratedaction" && tokLow != "@@flowname" && tokLow != "@@subflowname" {
				add(LayerSyntax, st.Line, "unsupported-annotation",
					fmt.Sprintf("%s lines drop the whole paste (only @@copilotGeneratedAction is confirmed to paste)", tok),
					"remove the annotation line")
			}
			if opts.AllowCloudConnectors || tokLow == "@@flowname" || tokLow == "@@subflowname" {
				nextIdx := k + 1
				for nextIdx < len(scan.Statements) && !scan.Statements[nextIdx].Comment && strings.HasPrefix(scan.Statements[nextIdx].Bare, "@@") {
					nextIdx++
				}
				if nextIdx >= len(scan.Statements) || scan.Statements[nextIdx].Comment {
					add(LayerSyntax, st.Line, "dangling-annotation",
						"an @@ line must be followed directly by an action (PAD drops the whole paste)",
						"place the annotation immediately before an action or remove it")
				}
			} else if k+1 >= len(scan.Statements) || scan.Statements[k+1].Comment || strings.HasPrefix(scan.Statements[k+1].Bare, "@@") {
				add(LayerSyntax, st.Line, "dangling-annotation",
					"an @@ line must be followed directly by an action (PAD drops the whole paste)",
					"place the annotation immediately before an action or remove it")
			}
			continue
		}

		if reRegionValid.MatchString(s) {
			continue
		}
		if reRegionLegacy.MatchString(s) {
			add(LayerSyntax, st.Line, "invalid-region-syntax",
				"REGION / END REGION drops the whole paste",
				"write **REGION Name / **ENDREGION")
			continue
		}
		if strings.HasPrefix(upper, "FUNCTION ") || upper == "FUNCTION" || upper == "END FUNCTION" {
			add(LayerSyntax, st.Line, "function-wrapper",
				"subflow definitions (FUNCTION ... END FUNCTION) cannot be pasted directly",
				"paste only the subflow body into its own subflow tab")
			continue
		}
		if strings.HasPrefix(upper, "EXIT FUNCTION") && !opts.IsSubflow {
			add(LayerSyntax, st.Line, "exit-function-in-main",
				"EXIT FUNCTION only works inside a subflow",
				"remove EXIT FUNCTION or move this code into a subflow")
			continue
		}

		prevAction := lastAction
		lastAction = nil
		inHandler := len(stack) > 0 && stack[len(stack)-1] == "handler"

		if inHandler && !isAllowedInHandler(upper) {
			if strings.HasPrefix(upper, "IF ") || upper == "IF" || strings.HasPrefix(upper, "IF(") ||
				strings.HasPrefix(upper, "LOOP ") || upper == "LOOP" ||
				strings.HasPrefix(upper, "SWITCH ") || upper == "SWITCH" ||
				strings.HasPrefix(upper, "BLOCK ") || upper == "BLOCK" {
				add(LayerSyntax, st.Line, "control-flow-in-error-handler",
					"IF / LOOP / SWITCH / BLOCK inside an error handler drops the whole paste",
					"set a flag inside the handler and branch after END")
			} else {
				add(LayerSyntax, st.Line, "disallowed-in-error-handler",
					"only SET, CALL, GOTO, and THROW ERROR are allowed inside ON BLOCK ERROR / ON ERROR",
					"move this action outside the error handler")
			}
		}

		if strings.HasPrefix(upper, "END ") || upper == "END" {
			if len(stack) > 0 {
				popped := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if popped == "handler" {
					group = nil
				}
			}
			continue
		}

		if strings.HasPrefix(upper, "ON BLOCK ERROR") {
			if strings.Contains(upper, "REPEAT") {
				add(LayerSyntax, st.Line, "on-block-error-repeat",
					"ON BLOCK ERROR has no REPEAT option",
					"use ON ERROR REPEAT n TIMES WAIT n on the individual action instead")
			} else if reOnBlockErrNamed.MatchString(s) && !reOnBlockErrAll.MatchString(s) && !reUserDefErrCode.MatchString(s) {
				add(LayerSyntax, st.Line, "invalid-on-block-error-name",
					"named ON BLOCK ERROR cases require custom error codes",
					"write ON BLOCK ERROR MyErr IsUserDefinedErrorCode: True")
			}
			if pendingHandler {
				stack = append(stack, "handler")
				pendingHandler = false
			}
			continue
		}

		if strings.HasPrefix(upper, "ON ERROR") {
			if strings.HasPrefix(upper, "ON ERROR GOTO") {
				add(LayerSyntax, st.Line, "on-error-goto",
					"ON ERROR GOTO Label drops the whole paste",
					"put GOTO Label inside ON ERROR ... END")
				continue
			}
			cont := inHandler && group != nil
			if !cont {
				stack = append(stack, "handler")
				group = &errGroup{rec: prevAction}
				if prevAction == nil {
					add(LayerSyntax, st.Line, "orphan-on-error",
						"ON ERROR must come directly after the action it handles",
						"attach ON ERROR immediately below an action")
				} else if prevAction.ErrorHandling != nil && !prevAction.ErrorHandling.OnError {
					add(LayerKB, st.Line, "unsupported-on-error",
						fmt.Sprintf("%s cannot raise errors; ON ERROR fails paste and cloud runs", prevAction.ActionID),
						"wrap it in BLOCK ... ON BLOCK ERROR instead")
				}
			}
			if strings.HasPrefix(upper, "ON ERROR REPEAT") {
				if cont {
					add(LayerSyntax, st.Line, "on-error-repeat-order",
						"ON ERROR REPEAT must be the first ON ERROR line after the action",
						"move ON ERROR REPEAT above other ON ERROR cases")
				}
				continue
			}
			if m := reOnErrorNamed.FindStringSubmatch(s); m != nil {
				errName := m[1]
				if group.sawDefault {
					add(LayerSyntax, st.Line, "on-error-after-default",
						fmt.Sprintf("ON ERROR %s appears after the default ON ERROR case", errName),
						"place named ON ERROR cases before the default ON ERROR")
				}
				if group.rec != nil && group.rec.ErrorHandling != nil && group.rec.ErrorHandling.OnError {
					if !containsExact(group.rec.ErrorHandling.Errors, errName) {
						sugg := "use plain ON ERROR"
						if len(group.rec.ErrorHandling.Errors) > 0 {
							sugg = "valid errors: " + strings.Join(group.rec.ErrorHandling.Errors, ", ")
						}
						add(LayerKB, st.Line, "unknown-error-name",
							fmt.Sprintf("%s declares no error %q", group.rec.ActionID, errName),
							sugg)
					}
				}
			} else if strings.TrimSpace(upper) == "ON ERROR" {
				if group.sawDefault {
					add(LayerSyntax, st.Line, "duplicate-default-on-error",
						"two default ON ERROR cases for the same action",
						"keep a single default ON ERROR block")
				}
				group.sawDefault = true
			}
			continue
		}

		if strings.HasPrefix(upper, "BLOCK ") || upper == "BLOCK" {
			stack = append(stack, "block")
			pendingHandler = true
			continue
		}
		pendingHandler = false

		if m := reElseIfWrapped.FindStringSubmatch(s); m != nil && isActionCall(strings.TrimSpace(m[1])) {
			add(LayerSyntax, st.Line, "elseif-action-call",
				"ELSE IF (Action ...) THEN drops the whole paste",
				"use ELSE with a nested IF (Action ...) THEN ... END")
			continue
		}

		if reSimpleControl.MatchString(s) || (strings.HasPrefix(upper, "WAIT ") && !strings.HasPrefix(upper, "WAIT (")) {
			reservedIn(st.Line, s, "")
			if m := reElseIfCond.FindStringSubmatch(s); m != nil {
				checkUnaryNot(st.Line, m[1])
				usesIn(st.Line, m[1])
			} else if m := reSimpleWait.FindStringSubmatch(s); m != nil && !strings.HasPrefix(upper, "WAIT (") {
				usesIn(st.Line, m[1])
			}
			continue
		}

		if strings.HasPrefix(upper, "CASE ") || upper == "CASE" || strings.HasPrefix(upper, "CASE=") ||
			strings.HasPrefix(upper, "CASE<") || strings.HasPrefix(upper, "CASE>") {
			if !reCaseOp.MatchString(s) {
				add(LayerSyntax, st.Line, "case-missing-operator",
					"CASE requires a comparison operator (drops the whole paste)",
					"use CASE = x, <>, >, <, >=, or <=")
			}
			reservedIn(st.Line, s, "")
			rest := reCaseOp.ReplaceAllString(s, "")
			if rest == s {
				rest = strings.TrimSpace(s[len("CASE"):])
			}
			usesIn(st.Line, rest)
			continue
		}

		if strings.HasPrefix(upper, "SWITCH ") || upper == "SWITCH" {
			stack = append(stack, "other")
			reservedIn(st.Line, s, "")
			usesIn(st.Line, strings.TrimSpace(s[len("SWITCH"):]))
			continue
		}

		if m := reErrorArrow.FindStringSubmatch(s); m != nil {
			varName(st.Line, m[1], "variable")
			continue
		}
		if m := reSetRaw.FindStringSubmatch(s); m != nil {
			varName(st.Line, m[1], "variable")
			rhs := reSetRaw.ReplaceAllString(s, "")
			reservedIn(st.Line, rhs, "")
			checkUnaryNot(st.Line, rhs)
			usesIn(st.Line, rhs)
			continue
		}
		if m := reLoopForeachRaw.FindStringSubmatch(s); m != nil {
			stack = append(stack, "other")
			varName(st.Line, m[1], "loop variable")
			reservedIn(st.Line, s, "")
			usesIn(st.Line, reLoopForeachRaw.ReplaceAllString(s, ""))
			continue
		}
		if m := reLoopFromRaw.FindStringSubmatch(s); m != nil {
			stack = append(stack, "other")
			varName(st.Line, m[1], "loop variable")
			reservedIn(st.Line, s, "")
			expr := reLoopFromRaw.ReplaceAllString(s, "")
			expr = regexp.MustCompile(`(?i)\b(TO|STEP)\b`).ReplaceAllString(expr, " ")
			usesIn(st.Line, expr)
			continue
		}

		// Wrapped conditional action calls: IF (Action) THEN, WAIT (Action) FOR t, LOOP WHILE (Action)
		var wrappedInner string
		hasWrapped := false
		if m := reWrappedWaitFor.FindStringSubmatch(s); m != nil {
			wrappedInner = m[2]
			hasWrapped = true
			if !strings.Contains(strings.ToUpper(m[3]), "THEN") {
				usesIn(st.Line, m[3])
			}
		} else if m := reWrappedCond.FindStringSubmatch(s); m != nil {
			wrappedInner = m[2]
			hasWrapped = true
		}

		isIfOrLoop := strings.HasPrefix(upper, "IF ") || upper == "IF" || strings.HasPrefix(upper, "IF(") ||
			strings.HasPrefix(upper, "LOOP ") || upper == "LOOP"
		isAction := !isIfOrLoop
		if hasWrapped {
			isAction = isActionCall(strings.TrimSpace(wrappedInner))
		}
		if isIfOrLoop {
			stack = append(stack, "other")
		}
		if !isAction {
			reservedIn(st.Line, s, "")
			cond := s
			if strings.HasPrefix(upper, "LOOP WHILE") {
				cond = cond[len("LOOP WHILE"):]
			} else if strings.HasPrefix(upper, "IF") {
				cond = cond[len("IF"):]
			}
			if strings.HasSuffix(strings.ToUpper(cond), "THEN") {
				cond = cond[:len(cond)-len("THEN")]
			}
			if strings.HasPrefix(upper, "IF ") || strings.HasPrefix(upper, "IF(") || strings.HasPrefix(upper, "LOOP WHILE") {
				checkUnaryNot(st.Line, cond)
			}
			usesIn(st.Line, cond)
			continue
		}

		actionLines++
		pa := ParseAction(s)
		if opts.AllowCloudConnectors && strings.EqualFold(pa.ID, "External.InvokeCloudConnector") {
			lastAction = &ActionSpec{ActionID: pa.ID, Module: "External"}
			for _, o := range pa.Outputs {
				varName(st.Line, o.Var, "output variable")
			}
			reservedIn(st.Line, strings.TrimPrefix(s, pa.ID), "")
			continue
		}
		if strings.EqualFold(pa.ID, "External.RunFlow") ||
			strings.EqualFold(pa.ID, "External.RunTestSubflow") ||
			strings.EqualFold(pa.ID, "External.RunTestFlow") {
			lastAction = &ActionSpec{ActionID: pa.ID, Module: "External"}
			for _, a := range pa.Args {
				usesIn(st.Line, a.Value)
			}
			for _, o := range pa.Outputs {
				varName(st.Line, o.Var, "output variable")
			}
			reservedIn(st.Line, strings.TrimPrefix(s, pa.ID), "")
			continue
		}

		if catalog != nil {
			rec, ok := catalog.LookupAction(pa.ID)
			if !ok {
				sugg := ""
				if cands := catalog.SuggestActionIDs(pa.ID, 3); len(cands) > 0 {
					sugg = "did you mean: " + strings.Join(cands, ", ")
				}
				add(LayerKB, st.Line, "unknown-action",
					fmt.Sprintf("unknown action %q", pa.ID), sugg)
				continue
			}
			recCopy := rec
			lastAction = &recCopy
			validateActionKB(st.Line, pa, rec, catalog, defined, reported, usesIn, varName, add)
		} else {
			for _, a := range pa.Args {
				usesIn(st.Line, a.Value)
			}
			for _, o := range pa.Outputs {
				varName(st.Line, o.Var, "output variable")
			}
		}

		reservedIn(st.Line, strings.TrimPrefix(s, pa.ID), "")
	}

	errCount := 0
	for _, d := range diags {
		if d.Severity == SeverityError {
			errCount++
		}
	}
	return CheckUnitResult{
		Diagnostics: diags,
		ActionLines: actionLines,
		ErrorCount:  errCount,
	}
}

func isAllowedInHandler(upper string) bool {
	return strings.HasPrefix(upper, "SET ") ||
		strings.HasPrefix(upper, "CALL ") ||
		strings.HasPrefix(upper, "GOTO ") ||
		strings.HasPrefix(upper, "THROW ERROR") ||
		upper == "END" || strings.HasPrefix(upper, "END ") ||
		strings.HasPrefix(upper, "ON ERROR") ||
		strings.HasPrefix(upper, "ON BLOCK ERROR")
}

func containsExact(list []string, target string) bool {
	return slices.Contains(list, target)
}
