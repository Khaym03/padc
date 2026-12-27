package robin

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// StaticFinding represents a Microsoft PAD Static Analysis rule violation detected in Robin code.
type StaticFinding struct {
	RuleID  string `json:"rule_id"`
	Unit    string `json:"unit"` // "Main", subflow name, or "(flow)"
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

func (f StaticFinding) String() string {
	if f.Line > 0 {
		return fmt.Sprintf("[warn:%s] %s línea %d: %s", f.RuleID, f.Unit, f.Line, f.Message)
	}
	return fmt.Sprintf("[warn:%s] %s: %s", f.RuleID, f.Unit, f.Message)
}

// AnalyzeFlowDiagnostics runs AnalyzeFlow and maps each StaticFinding to a unified LayerStatic warning Diagnostic.
func AnalyzeFlowDiagnostics(in FlowAnalysisInput, fileByUnit map[string]string) []Diagnostic {
	findings := AnalyzeFlow(in)
	diags := make([]Diagnostic, 0, len(findings))
	for _, f := range findings {
		file := ""
		if fileByUnit != nil {
			file = fileByUnit[strings.ToLower(strings.TrimSpace(f.Unit))]
		}
		diags = append(diags, Diagnostic{
			Layer:    LayerStatic,
			Severity: SeverityWarning,
			File:     file,
			Unit:     f.Unit,
			Line:     f.Line,
			Rule:     f.RuleID,
			Message:  f.Message,
		})
	}
	return diags
}

// FlowArgInfo captures metadata of a flow Input/Output argument for static analysis.
type FlowArgInfo struct {
	Name            string
	Direction       string // "Input" or "Output"
	HasDefaultValue bool
}

// FlowAnalysisInput bundles all units, argument metadata, and sensitive variable names of a flow.
type FlowAnalysisInput struct {
	ArgNames      []string       // Legacy convenience list (used when Arguments is empty)
	Arguments     []FlowArgInfo  // Full argument metadata (direction + default value check)
	SensitiveVars []string       // Variables listed in @SENSITIVE: [...]
	Units         []AnalysisUnit // Main + all subflows
	Catalog       ActionCatalog  // Optional action catalog for enum/action-call disambiguation
}

// AnalysisUnit is a single Robin unit (Main or a subflow) to analyze.
type AnalysisUnit struct {
	Name         string
	IsMain       bool
	IsLocal      bool
	Code         string
	InputParams  []string
	OutputParams []string
}

var (
	reOutputArrow      = regexp.MustCompile(`=>\s*([A-Za-z_][A-Za-z0-9_.]*)`)
	reSetVar           = regexp.MustCompile(`^SET\s+([A-Za-z_][A-Za-z0-9_.]*)\s+TO\b`)
	reSetSplit         = regexp.MustCompile(`(?i)^SET\s+(.+?)\s+TO(?:\s+(.*))?$`)
	reLoopForeach      = regexp.MustCompile(`^LOOP\s+FOREACH\s+([A-Za-z_][A-Za-z0-9_]*)\s+IN\b`)
	reLoopForeachRHS   = regexp.MustCompile(`(?i)^LOOP\s+FOREACH\s+(?:GLOBAL\.)?[\p{L}_][\p{L}\p{N}_]*\s+IN\s+(.*)$`)
	reLoopFrom         = regexp.MustCompile(`^LOOP\s+([A-Za-z_][A-Za-z0-9_]*)\s+FROM\b`)
	reLoopFromRHS      = regexp.MustCompile(`(?i)^LOOP\s+(?:GLOBAL\.)?[\p{L}_][\p{L}\p{N}_]*\s+FROM\s+(.*)$`)
	reCallStrip        = regexp.MustCompile(`(?i)^CALL\s+(?:'(?:\\'|[^'])*'|\S+)\s*`)
	reOutputBindQuoted = regexp.MustCompile(`@?'[^']*'\s*=>\s*(?:GLOBAL\.)?[\p{L}_][\p{L}\p{N}_.]*`)
	reOutputBindNamed  = regexp.MustCompile(`@?[\p{L}_][\p{L}\p{N}_.]*\s*=>\s*(?:GLOBAL\.)?[\p{L}_][\p{L}\p{N}_.]*`)
	reOutputBindBare   = regexp.MustCompile(`=>\s*(?:GLOBAL\.)?[\p{L}_][\p{L}\p{N}_.]*`)
	reParamKeyQuoted   = regexp.MustCompile(`@?'[^']*'\s*:`)
	reParamKeyNamed    = regexp.MustCompile(`@?[\p{L}_][\p{L}\p{N}_.]*\s*:`)
	reHardWait         = regexp.MustCompile(`^WAIT\s+(\d+(?:\.\d+)?)\s*$`)
	reInfiniteWhile    = regexp.MustCompile(`(?i)^LOOP\s+WHILE\s*\(?\s*(true|1\s*=\s*1)\s*\)?\s*$`)
	reHardcodedPwd     = regexp.MustCompile(`(?i)\bPassword:\s*(\$'''[^']*'''|'[^']*')`)
)

const (
	maxVarNameLen     = 40
	maxIOArgs         = 25
	maxIfNesting      = 5
	maxWaitActions    = 10
	maxHardWaitSec    = 600.0
	minSubflowActs    = 5
	maxSubflowActions = 50
)

// AnalyzeFlow evaluates Microsoft's official Power Automate Desktop Static Analysis rules across a flow:
//  1. unsafe-password: hardcoded plaintext Password parameter or non-sensitive *Password*/*Secret* variable
//  2. subflow-recursion: direct or mutual CALL cycle between subflows
//  3. variable-length: variable / argument / subflow parameter name > 40 chars
//  4. input-default-values: Input variables without a default value
//  5. io-threshold: total Input/Output variables > 25
//  6. empty-on-block-error / empty-on-error: empty ON BLOCK ERROR or bare empty ON ERROR silently swallowing errors
//  7. nested-if: IF nesting depth > 5 levels
//  8. incomplete-if: empty IF, ELSE IF, or ELSE branch
//  9. infinite-loop: LOOP WHILE True / 1=1 without EXIT LOOP / EXIT FUNCTION / GOTO
//
// 10. wait-count: > 10 WAIT actions across the flow
// 11. immense-wait: hardcoded WAIT > 600s
// 12. unreached-actions: enabled statements after unconditional EXIT FUNCTION / EXIT LOOP / NEXT LOOP / GOTO
// 13. not-needed-subflow: subflow with < 5 enabled actions
// Plus bonus hygiene check: unused-output-var (action `=> Var` never referenced anywhere in the flow).
func AnalyzeFlow(in FlowAnalysisInput) []StaticFinding {
	var findings []StaticFinding

	args := in.Arguments
	if len(args) == 0 && len(in.ArgNames) > 0 {
		for _, n := range in.ArgNames {
			args = append(args, FlowArgInfo{Name: n, Direction: "Input", HasDefaultValue: true})
		}
	}

	// Rule: Threshold on number of input and output variables (>25)
	if len(args) > maxIOArgs {
		findings = append(findings, StaticFinding{
			RuleID:  "io-threshold",
			Unit:    "(flow)",
			Message: fmt.Sprintf("el flow declara %d variables Input/Output (límite recomendado: %d)", len(args), maxIOArgs),
		})
	}
	for _, arg := range args {
		if len([]rune(arg.Name)) > maxVarNameLen {
			findings = append(findings, StaticFinding{
				RuleID:  "variable-length",
				Unit:    "(flow)",
				Message: fmt.Sprintf("el argumento %q tiene %d caracteres (límite: %d)", arg.Name, len([]rune(arg.Name)), maxVarNameLen),
			})
		}
		// Rule: Input variable default values (Microsoft PAD requires default values on Input args)
		if strings.EqualFold(arg.Direction, "Input") && !arg.HasDefaultValue {
			findings = append(findings, StaticFinding{
				RuleID:  "input-default-values",
				Unit:    "(flow)",
				Message: fmt.Sprintf("la variable de entrada %q no tiene valor por defecto asignado", arg.Name),
			})
		}
	}

	sensitiveSet := make(map[string]struct{}, len(in.SensitiveVars))
	for _, sv := range in.SensitiveVars {
		sensitiveSet[strings.ToLower(strings.TrimSpace(sv))] = struct{}{}
	}

	// Collect scope-aware variable reads across all units.
	unitLocalReads := make([]map[string]struct{}, len(in.Units))
	sharedGlobalReads := make(map[string]struct{})
	for i, u := range in.Units {
		localReads, globalReads := collectUnitVarReads(u.Code, in.Catalog)
		unitLocalReads[i] = localReads
		if !isLocalUnit(u) {
			for k := range localReads {
				sharedGlobalReads[k] = struct{}{}
			}
		}
		for k := range globalReads {
			sharedGlobalReads[k] = struct{}{}
		}
	}

	// Flag flow-level Input arguments that are never read in any global scope (or via GLOBAL.<Arg>).
	// Only run when full Arguments metadata is provided (legacy ArgNames callers don't specify directions).
	if len(in.Arguments) > 0 {
		seenUnusedInputs := make(map[string]struct{})
		for _, arg := range in.Arguments {
			if !strings.EqualFold(arg.Direction, "Input") {
				continue
			}
			aLow := strings.ToLower(strings.TrimSpace(arg.Name))
			if aLow == "" {
				continue
			}
			if _, read := sharedGlobalReads[aLow]; !read {
				if _, dup := seenUnusedInputs[aLow]; !dup {
					seenUnusedInputs[aLow] = struct{}{}
					findings = append(findings, StaticFinding{
						RuleID:  "unused-variable",
						Unit:    "(flow)",
						Message: fmt.Sprintf("la variable de entrada %q nunca se lee en el flow", arg.Name),
					})
				}
			}
		}
	}

	flowOutputArgs := make(map[string]struct{})
	for _, a := range args {
		if strings.EqualFold(a.Direction, "Output") {
			flowOutputArgs[strings.ToLower(a.Name)] = struct{}{}
		}
	}

	totalWaits := 0
	callGraph := make(map[string][]string)
	calledSubflows := make(map[string]struct{})
	canonicalName := make(map[string]string)

	for i, u := range in.Units {
		uKey := strings.ToLower(strings.TrimSpace(u.Name))
		canonicalName[uKey] = u.Name

		// Check subflow parameter lengths (>40 chars).
		for _, p := range append(slices.Clone(u.InputParams), u.OutputParams...) {
			if len([]rune(p)) > maxVarNameLen {
				findings = append(findings, StaticFinding{
					RuleID:  "variable-length",
					Unit:    u.Name,
					Message: fmt.Sprintf("el parámetro %q excede el límite de %d caracteres (%d)", p, maxVarNameLen, len([]rune(p))),
				})
			}
		}

		unitFindings, waitCount, calls := analyzeUnit(u, sensitiveSet, unitLocalReads[i], sharedGlobalReads, isLocalUnit(u), flowOutputArgs)
		findings = append(findings, unitFindings...)
		totalWaits += waitCount
		for _, target := range calls {
			calledSubflows[target] = struct{}{}
		}
		if !u.IsMain && len(calls) > 0 {
			callGraph[uKey] = calls
		}
	}

	// Rule: Unused subflows (declared subflow never called by Main or any other subflow)
	for _, u := range in.Units {
		if u.IsMain {
			continue
		}
		uKey := strings.ToLower(strings.TrimSpace(u.Name))
		if _, called := calledSubflows[uKey]; !called {
			findings = append(findings, StaticFinding{
				RuleID:  "unused-subflow",
				Unit:    u.Name,
				Message: "subflow nunca invocado mediante CALL en el flow",
			})
		}
	}

	// Rule: Misuse of wait actions (>10 WAIT actions across flow)
	if totalWaits > maxWaitActions {
		findings = append(findings, StaticFinding{
			RuleID:  "wait-count",
			Unit:    "(flow)",
			Message: fmt.Sprintf("el flow tiene %d acciones WAIT (límite recomendado: %d)", totalWaits, maxWaitActions),
		})
	}

	// Rule: Recursion between subflows
	findings = append(findings, detectCallCycles(callGraph, canonicalName)...)

	return findings
}

type blockFrame struct {
	kind            string // "IF", "LOOP", "SWITCH", "BLOCK", "ON BLOCK ERROR", "ON ERROR"
	line            int
	branchKind      string // "IF", "ELSE IF", "ELSE"
	branchLine      int
	branchActionCnt int
	bodyActionCnt   int
	hasBareOnError  bool // True when a bare `ON ERROR` clause (not REPEAT) was seen inside an ON ERROR block
	bareOnErrorLine int
	bareOnErrorCnt  int
	isInfiniteWhile bool
	hasLoopExit     bool
	terminated      bool
	reportedUnrch   bool
}

func isLocalUnit(u AnalysisUnit) bool {
	return !u.IsMain && (u.IsLocal || len(u.InputParams) > 0 || len(u.OutputParams) > 0)
}

type assignedVar struct {
	name     string
	isGlobal bool
}

func analyzeUnit(
	u AnalysisUnit,
	sensitiveSet map[string]struct{},
	unitLocalReads map[string]struct{},
	sharedGlobalReads map[string]struct{},
	uIsLocal bool,
	flowOutputArgs map[string]struct{},
) ([]StaticFinding, int, []string) {
	normalized := normalizeNewlines(strings.TrimPrefix(u.Code, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var findings []StaticFinding
	var stack []blockFrame
	var calls []string
	seenLongVars := make(map[string]struct{})
	seenCalls := make(map[string]struct{})
	seenPwdVars := make(map[string]struct{})
	seenUnusedVars := make(map[string]struct{})

	subflowOutParams := make(map[string]struct{}, len(u.OutputParams))
	for _, p := range u.OutputParams {
		subflowOutParams[strings.ToLower(p)] = struct{}{}
	}

	state := quoteNone
	ifDepth := 0
	reportedDeepIf := false
	enabledActions := 0
	visualActions := 0 // Matches PAD Designer's numbered action gutter (includes IF/ELSE/END/REGION, excludes inline ON ERROR clauses)
	waitCount := 0
	topTerminated := false
	topReportedUnrch := false

	for idx, line := range lines {
		lineNum := idx + 1
		startsInStr := state != quoteNone
		state = scanLineQuoteState(line, state)
		if startsInStr {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@@") || strings.HasPrefix(trimmed, "@SENSITIVE:") {
			continue
		}
		if strings.HasPrefix(trimmed, "DISABLE ") {
			continue
		}
		if hasKeyword(trimmed, "**REGION") || hasKeyword(trimmed, "**ENDREGION") ||
			hasKeyword(trimmed, "REGION") || hasKeyword(trimmed, "ENDREGION") {
			visualActions++
			continue
		}

		// Branch delimiters inside IF / SWITCH.
		if isElseIf(trimmed) || trimmed == "ELSE" || hasKeyword(trimmed, "CASE") || trimmed == "DEFAULT" {
			visualActions++
			if len(stack) > 0 {
				top := &stack[len(stack)-1]
				if top.kind == "IF" {
					// Validate the branch we are leaving.
					if top.branchActionCnt == 0 {
						findings = append(findings, StaticFinding{
							RuleID:  "incomplete-if",
							Unit:    u.Name,
							Line:    top.branchLine,
							Message: fmt.Sprintf("rama %s vacía (sin acciones habilitadas)", top.branchKind),
						})
					}
					if trimmed == "ELSE" {
						top.branchKind = "ELSE"
					} else {
						top.branchKind = "ELSE IF"
					}
					top.branchLine = lineNum
					top.branchActionCnt = 0
					top.terminated = false
					top.reportedUnrch = false
				} else if top.kind == "SWITCH" {
					top.terminated = false
					top.reportedUnrch = false
				}
			}
			continue
		}

		if trimmed == "END" {
			if len(stack) > 0 {
				popped := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if popped.kind != "ON ERROR" && popped.kind != "ON BLOCK ERROR" {
					visualActions++
				}
				switch popped.kind {
				case "IF":
					ifDepth--
					if ifDepth <= maxIfNesting {
						reportedDeepIf = false
					}
					if popped.branchActionCnt == 0 {
						findings = append(findings, StaticFinding{
							RuleID:  "incomplete-if",
							Unit:    u.Name,
							Line:    popped.branchLine,
							Message: fmt.Sprintf("rama %s vacía (sin acciones habilitadas)", popped.branchKind),
						})
					}
				case "ON BLOCK ERROR":
					if popped.bodyActionCnt == 0 {
						findings = append(findings, StaticFinding{
							RuleID:  "empty-on-block-error",
							Unit:    u.Name,
							Line:    popped.line,
							Message: "bloque ON BLOCK ERROR vacío sin manejo de errores",
						})
					}
				case "ON ERROR":
					if popped.hasBareOnError && popped.bareOnErrorCnt == 0 {
						findings = append(findings, StaticFinding{
							RuleID:  "empty-on-error",
							Unit:    u.Name,
							Line:    popped.bareOnErrorLine,
							Message: "bloque ON ERROR vacío: ignora y silencia errores sin registrar ni manejar el fallo",
						})
					}
				case "LOOP":
					if popped.isInfiniteWhile && !popped.hasLoopExit {
						findings = append(findings, StaticFinding{
							RuleID:  "infinite-loop",
							Unit:    u.Name,
							Line:    popped.line,
							Message: "bucle infinito (LOOP WHILE siempre verdadero sin EXIT LOOP / EXIT FUNCTION)",
						})
					}
				}
			}
			continue
		}

		// Handle sibling `ON ERROR` clauses inside an already open `ON ERROR` block before counting actions.
		if hasKeyword(trimmed, "ON ERROR") && len(stack) > 0 && stack[len(stack)-1].kind == "ON ERROR" {
			top := &stack[len(stack)-1]
			if isBareOnErrorClause(trimmed) {
				top.hasBareOnError = true
				top.bareOnErrorLine = lineNum
				top.bareOnErrorCnt = 0
			}
			top.terminated = false
			top.reportedUnrch = false
			continue
		}

		// Check unreached actions before recording this statement.
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.terminated && !top.reportedUnrch && !hasKeyword(trimmed, "LABEL") {
				top.reportedUnrch = true
				findings = append(findings, StaticFinding{
					RuleID:  "unreached-actions",
					Unit:    u.Name,
					Line:    lineNum,
					Message: "acción inalcanzable después de EXIT FUNCTION / EXIT LOOP / NEXT LOOP / GOTO",
				})
			}
		} else if topTerminated && !topReportedUnrch && !hasKeyword(trimmed, "LABEL") {
			topReportedUnrch = true
			findings = append(findings, StaticFinding{
				RuleID:  "unreached-actions",
				Unit:    u.Name,
				Line:    lineNum,
				Message: "acción inalcanzable después de EXIT FUNCTION / GOTO",
			})
		}

		if hasKeyword(trimmed, "LABEL") {
			if len(stack) > 0 {
				stack[len(stack)-1].terminated = false
				stack[len(stack)-1].reportedUnrch = false
			} else {
				topTerminated = false
				topReportedUnrch = false
			}
			continue
		}

		// Count this enabled action inside enclosing block(s).
		// In PAD Designer, inline ON ERROR and ON BLOCK ERROR handler clauses are embedded in the action/BLOCK dialog,
		// so they do not add separate numbered rows in the action gutter.
		enabledActions++
		inErrorHandler := len(stack) > 0 && (stack[len(stack)-1].kind == "ON ERROR" || stack[len(stack)-1].kind == "ON BLOCK ERROR")
		if !hasKeyword(trimmed, "ON ERROR") && !hasKeyword(trimmed, "ON BLOCK ERROR") && !inErrorHandler {
			visualActions++
		}
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			top.bodyActionCnt++
			if top.kind == "IF" {
				top.branchActionCnt++
			}
			if top.kind == "ON ERROR" && top.hasBareOnError {
				top.bareOnErrorCnt++
			}
		}

		// Check variable length (>40 chars), password sensitivity, and unused assigned variables.
		assigned := extractAssignedVars(trimmed)
		for _, av := range assigned {
			vName := av.name
			if len([]rune(vName)) > maxVarNameLen {
				vKey := strings.ToLower(vName)
				if _, dup := seenLongVars[vKey]; !dup {
					seenLongVars[vKey] = struct{}{}
					findings = append(findings, StaticFinding{
						RuleID:  "variable-length",
						Unit:    u.Name,
						Line:    lineNum,
						Message: fmt.Sprintf("variable %q excede el límite de %d caracteres (%d)", vName, maxVarNameLen, len([]rune(vName))),
					})
				}
			}
			if looksLikePasswordVar(vName) {
				vKey := strings.ToLower(vName)
				if _, isSens := sensitiveSet[vKey]; !isSens {
					if _, dup := seenPwdVars[vKey]; !dup {
						seenPwdVars[vKey] = struct{}{}
						findings = append(findings, StaticFinding{
							RuleID:  "unsafe-password",
							Unit:    u.Name,
							Line:    lineNum,
							Message: fmt.Sprintf("la variable %q parece una contraseña/secreto y no está marcada en @SENSITIVE", vName),
						})
					}
				}
			}
		}

		// Check hardcoded plaintext Password: '...' parameters.
		if m := reHardcodedPwd.FindStringSubmatch(trimmed); len(m) == 2 {
			val := strings.Trim(strings.TrimPrefix(m[1], "$"), "'")
			if val != "" && !strings.Contains(val, "%") {
				findings = append(findings, StaticFinding{
					RuleID:  "unsafe-password",
					Unit:    u.Name,
					Line:    lineNum,
					Message: "contraseña hardcodeada en texto plano en parámetro Password (usa entrada cifrada o variable sensible)",
				})
			}
		}

		// Check assigned variables (`SET Var TO`, `LOOP`, and `=> Var`) that are never read in scope.
		for _, av := range assigned {
			vName := av.name
			vLow := strings.ToLower(vName)
			isGlobalTarget := !uIsLocal || av.isGlobal
			var isRead bool
			if isGlobalTarget {
				if _, isFlowOut := flowOutputArgs[vLow]; isFlowOut {
					continue
				}
				_, isRead = sharedGlobalReads[vLow]
			} else {
				if _, isSubOut := subflowOutParams[vLow]; isSubOut {
					continue
				}
				_, isRead = unitLocalReads[vLow]
			}
			if !isRead {
				if _, dup := seenUnusedVars[vLow]; !dup {
					seenUnusedVars[vLow] = struct{}{}
					findings = append(findings, StaticFinding{
						RuleID:  "unused-variable",
						Unit:    u.Name,
						Line:    lineNum,
						Message: fmt.Sprintf("la variable %q se asigna pero nunca se lee en el flow", vName),
					})
				}
			}
		}

		// Check WAIT actions & hardcoded immense wait times (>600s).
		if hasKeyword(trimmed, "WAIT") {
			waitCount++
			if m := reHardWait.FindStringSubmatch(trimmed); len(m) == 2 {
				if secs, err := strconv.ParseFloat(m[1], 64); err == nil && secs > maxHardWaitSec {
					findings = append(findings, StaticFinding{
						RuleID:  "immense-wait",
						Unit:    u.Name,
						Line:    lineNum,
						Message: fmt.Sprintf("WAIT fijo de %.0fs excede el límite de %.0fs", secs, maxHardWaitSec),
					})
				}
			}
		}

		// Track CALL <Subflow> for recursion detection.
		if hasKeyword(trimmed, "CALL") {
			if target := extractCallTarget(trimmed); target != "" {
				tKey := strings.ToLower(target)
				if _, dup := seenCalls[tKey]; !dup {
					seenCalls[tKey] = struct{}{}
					calls = append(calls, tKey)
				}
			}
		}

		// Push new block frames or mark loop exits / branch terminations.
		switch {
		case hasKeyword(trimmed, "IF"):
			ifDepth++
			if ifDepth > maxIfNesting && !reportedDeepIf {
				reportedDeepIf = true
				findings = append(findings, StaticFinding{
					RuleID:  "nested-if",
					Unit:    u.Name,
					Line:    lineNum,
					Message: fmt.Sprintf("IF anidado en nivel %d (máximo recomendado: %d)", ifDepth, maxIfNesting),
				})
			}
			stack = append(stack, blockFrame{
				kind:       "IF",
				line:       lineNum,
				branchKind: "IF",
				branchLine: lineNum,
			})
		case hasKeyword(trimmed, "LOOP"):
			stack = append(stack, blockFrame{
				kind:            "LOOP",
				line:            lineNum,
				isInfiniteWhile: reInfiniteWhile.MatchString(trimmed),
			})
		case hasKeyword(trimmed, "SWITCH"):
			stack = append(stack, blockFrame{kind: "SWITCH", line: lineNum})
		case hasKeyword(trimmed, "ON BLOCK ERROR"):
			stack = append(stack, blockFrame{kind: "ON BLOCK ERROR", line: lineNum})
		case hasKeyword(trimmed, "BLOCK"):
			stack = append(stack, blockFrame{kind: "BLOCK", line: lineNum})
		case hasKeyword(trimmed, "ON ERROR"):
			bf := blockFrame{kind: "ON ERROR", line: lineNum}
			if isBareOnErrorClause(trimmed) {
				bf.hasBareOnError = true
				bf.bareOnErrorLine = lineNum
			}
			stack = append(stack, bf)
		case trimmed == "EXIT FUNCTION" || trimmed == "EXIT LOOP" || trimmed == "NEXT LOOP" || hasKeyword(trimmed, "GOTO"):
			if trimmed == "EXIT LOOP" || trimmed == "EXIT FUNCTION" || hasKeyword(trimmed, "GOTO") {
				for k := len(stack) - 1; k >= 0; k-- {
					if stack[k].kind == "LOOP" {
						stack[k].hasLoopExit = true
						break
					}
				}
			}
			if len(stack) > 0 {
				stack[len(stack)-1].terminated = true
			} else {
				topTerminated = true
			}
		}
	}

	// Check unused input parameters on local subflows.
	if uIsLocal {
		for _, p := range u.InputParams {
			pLow := strings.ToLower(strings.TrimSpace(p))
			if pLow == "" {
				continue
			}
			if _, read := unitLocalReads[pLow]; !read {
				if _, dup := seenUnusedVars[pLow]; !dup {
					seenUnusedVars[pLow] = struct{}{}
					findings = append(findings, StaticFinding{
						RuleID:  "unused-variable",
						Unit:    u.Name,
						Message: fmt.Sprintf("el parámetro de entrada %q nunca se lee en el subflow", p),
					})
				}
			}
		}
	}

	// Rule: Threshold on number of actions per subflow (>50 visual actions; applies to subflows only, not Main).
	if !u.IsMain && visualActions > maxSubflowActions {
		findings = append(findings, StaticFinding{
			RuleID:  "max-subflow-actions",
			Unit:    u.Name,
			Message: fmt.Sprintf("contiene %d acciones (límite recomendado por subflow: %d)", visualActions, maxSubflowActions),
		})
	}

	// Rule: Not needed subflow (<5 enabled actions in a non-Main subflow).
	if !u.IsMain && enabledActions < minSubflowActs {
		findings = append(findings, StaticFinding{
			RuleID:  "not-needed-subflow",
			Unit:    u.Name,
			Message: fmt.Sprintf("subflow con solo %d acciones habilitadas (mínimo recomendado por Microsoft: %d)", enabledActions, minSubflowActs),
		})
	}

	return findings, waitCount, calls
}

func isBareOnErrorClause(stmt string) bool {
	// `ON ERROR REPEAT 2 TIMES WAIT 5` is a retry policy; bare `ON ERROR` (or `ON ERROR <ErrorName>`) is a catch handler.
	return !strings.HasPrefix(stmt, "ON ERROR REPEAT")
}

func looksLikePasswordVar(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "password") || strings.Contains(low, "passwd") || strings.Contains(low, "secret")
}

func collectUnitVarReads(code string, catalog ActionCatalog) (map[string]struct{}, map[string]struct{}) {
	localReads := make(map[string]struct{})
	globalReads := make(map[string]struct{})

	scan := Scan(code)
	for _, st := range scan.Statements {
		if st.Comment {
			continue
		}
		trimmed := strings.TrimSpace(st.Bare)
		if trimmed == "" ||
			strings.HasPrefix(trimmed, "DISABLE ") ||
			strings.HasPrefix(trimmed, "@@") ||
			strings.HasPrefix(trimmed, "@SENSITIVE:") ||
			hasKeyword(trimmed, "**REGION") ||
			hasKeyword(trimmed, "**ENDREGION") ||
			hasKeyword(trimmed, "REGION") ||
			hasKeyword(trimmed, "ENDREGION") {
			continue
		}
		upper := strings.ToUpper(trimmed)
		if upper == "END" ||
			upper == "ELSE" ||
			upper == "NEXT LOOP" ||
			upper == "EXIT LOOP" ||
			upper == "EXIT FUNCTION" ||
			upper == "BLOCK" ||
			strings.HasPrefix(upper, "ON ERROR") ||
			strings.HasPrefix(upper, "ON BLOCK ERROR") ||
			strings.HasPrefix(upper, "LABEL ") ||
			strings.HasPrefix(upper, "GOTO ") {
			continue
		}

		for _, x := range st.Exprs {
			extractExprReadVars(x.Expr, catalog, localReads, globalReads)
		}

		if strings.HasPrefix(upper, "ERROR") && strings.Contains(trimmed, "=>") {
			continue
		}

		if m := reSetSplit.FindStringSubmatch(trimmed); m != nil {
			lhs := strings.TrimSpace(m[1])
			rhs := m[2]
			if strings.Contains(lhs, "[") {
				extractExprReadVars(lhs, catalog, localReads, globalReads)
			}
			extractExprReadVars(rhs, catalog, localReads, globalReads)
			continue
		}

		if m := reLoopForeachRHS.FindStringSubmatch(trimmed); m != nil {
			extractExprReadVars(m[1], catalog, localReads, globalReads)
			continue
		}
		if m := reLoopFromRHS.FindStringSubmatch(trimmed); m != nil {
			extractExprReadVars(m[1], catalog, localReads, globalReads)
			continue
		}

		if m := reWrappedWaitFor.FindStringSubmatch(trimmed); m != nil {
			inner := strings.TrimSpace(m[2])
			if isActionCallForReads(inner, catalog) {
				extractActionArgsReads(inner, catalog, localReads, globalReads)
			} else {
				extractExprReadVars(inner, catalog, localReads, globalReads)
			}
			extractExprReadVars(m[3], catalog, localReads, globalReads)
			continue
		}
		if m := reWrappedCond.FindStringSubmatch(trimmed); m != nil {
			inner := strings.TrimSpace(m[2])
			if isActionCallForReads(inner, catalog) {
				extractActionArgsReads(inner, catalog, localReads, globalReads)
			} else {
				extractExprReadVars(inner, catalog, localReads, globalReads)
			}
			continue
		}

		if strings.HasPrefix(upper, "IF ") ||
			strings.HasPrefix(upper, "ELSE IF ") ||
			strings.HasPrefix(upper, "LOOP WHILE ") ||
			strings.HasPrefix(upper, "SWITCH ") ||
			strings.HasPrefix(upper, "CASE ") ||
			strings.HasPrefix(upper, "WAIT ") {
			extractExprReadVars(trimmed, catalog, localReads, globalReads)
			continue
		}

		if strings.HasPrefix(upper, "CALL ") {
			args := reCallStrip.ReplaceAllString(trimmed, "")
			stripParamsAndExtractReads(args, catalog, localReads, globalReads)
			continue
		}

		extractActionArgsReads(trimmed, catalog, localReads, globalReads)
	}

	return localReads, globalReads
}

func isActionCallForReads(inner string, catalog ActionCatalog) bool {
	first, rest, _ := strings.Cut(strings.TrimSpace(inner), " ")
	if first == "" {
		return false
	}
	if !strings.Contains(first, ".") {
		return false
	}
	if catalog != nil {
		mod, _, _ := strings.Cut(first, ".")
		return catalog.HasModule(mod)
	}
	if strings.Count(first, ".") >= 2 {
		return true
	}
	restTrim := strings.TrimSpace(rest)
	if strings.HasPrefix(restTrim, "=") || strings.HasPrefix(restTrim, "<") || strings.HasPrefix(restTrim, ">") ||
		strings.HasPrefix(restTrim, "+") || strings.HasPrefix(restTrim, "-") || strings.HasPrefix(restTrim, "*") ||
		strings.HasPrefix(restTrim, "/") {
		return false
	}
	return strings.Contains(restTrim, ":") || strings.Contains(restTrim, "=>")
}

func extractActionArgsReads(stmt string, catalog ActionCatalog, localReads, globalReads map[string]struct{}) {
	_, rest, hasArgs := strings.Cut(strings.TrimSpace(stmt), " ")
	if !hasArgs {
		return
	}
	stripParamsAndExtractReads(rest, catalog, localReads, globalReads)
}

func stripParamsAndExtractReads(args string, catalog ActionCatalog, localReads, globalReads map[string]struct{}) {
	cleaned := reSingleQuotedLit.ReplaceAllString(args, "''")
	cleaned = reOutputBindQuoted.ReplaceAllString(cleaned, " ")
	cleaned = reOutputBindNamed.ReplaceAllString(cleaned, " ")
	cleaned = reOutputBindBare.ReplaceAllString(cleaned, " ")
	cleaned = reParamKeyQuoted.ReplaceAllString(cleaned, " ")
	cleaned = reParamKeyNamed.ReplaceAllString(cleaned, " ")
	extractExprReadVars(cleaned, catalog, localReads, globalReads)
}

func extractExprReadVars(src string, catalog ActionCatalog, localReads, globalReads map[string]struct{}) {
	t := reSingleQuotedLit.ReplaceAllString(src, "''")
	if catalog != nil {
		t = reTripleDot.ReplaceAllStringFunc(t, func(match string) string {
			mod, _, _ := strings.Cut(match, ".")
			if catalog.HasModule(mod) {
				return " "
			}
			return match
		})
	}

	for i := 0; i < len(t); {
		r, size := utf8.DecodeRuneInString(t[i:])
		if !isIdentStart(r) {
			i += size
			continue
		}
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

		// Handle GLOBAL.<Var> explicitly so local subflows can read shared global variables.
		if strings.EqualFold(name, "GLOBAL") && i < len(t) && t[i] == '.' {
			j := i + 1
			if j < len(t) {
				nr, ns := utf8.DecodeRuneInString(t[j:])
				if isIdentStart(nr) {
					vStart := j
					j += ns
					for j < len(t) {
						mr, ms := utf8.DecodeRuneInString(t[j:])
						if !isIdentCont(mr) {
							break
						}
						j += ms
					}
					globalReads[strings.ToLower(t[vStart:j])] = struct{}{}
					i = j
					continue
				}
			}
		}

		// Skip function calls `Name(...)`.
		j := i
		for j < len(t) && (t[j] == ' ' || t[j] == '\t') {
			j++
		}
		if j < len(t) && t[j] == '(' {
			continue
		}

		low := strings.ToLower(name)
		if isPADKeyword(name) {
			continue
		}
		if _, skip := notVars[low]; skip {
			continue
		}
		localReads[low] = struct{}{}
	}
}

func isElseIf(stmt string) bool {
	return strings.HasPrefix(stmt, "ELSE IF ") || strings.HasPrefix(stmt, "ELSE IF(")
}

func extractAssignedVars(stmt string) []assignedVar {
	var vars []assignedVar
	if m := reSetVar.FindStringSubmatch(stmt); len(m) == 2 {
		vars = append(vars, parseAssignedVar(m[1]))
	}
	if m := reLoopForeach.FindStringSubmatch(stmt); len(m) == 2 {
		vars = append(vars, parseAssignedVar(m[1]))
	}
	if m := reLoopFrom.FindStringSubmatch(stmt); len(m) == 2 {
		vars = append(vars, parseAssignedVar(m[1]))
	}
	for _, m := range reOutputArrow.FindAllStringSubmatch(stmt, -1) {
		if len(m) == 2 {
			vars = append(vars, parseAssignedVar(m[1]))
		}
	}
	return vars
}

func parseAssignedVar(raw string) assignedVar {
	isGlobal := len(raw) >= len("GLOBAL.") && strings.EqualFold(raw[:len("GLOBAL.")], "GLOBAL.")
	s := raw
	if isGlobal {
		s = raw[len("GLOBAL."):]
	}
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		s = s[:dot]
	}
	return assignedVar{name: s, isGlobal: isGlobal}
}

func extractCallTarget(stmt string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(stmt, "CALL"))
	if rest == "" {
		return ""
	}
	if strings.HasPrefix(rest, "'") {
		name, _ := readRobinString(rest, 0)
		return name
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// ExtractSensitiveVars parses `@SENSITIVE: [Var1, Var2]` lines from a full Robin script.
func ExtractSensitiveVars(fullScript string) []string {
	var out []string
	norm := normalizeNewlines(strings.TrimPrefix(fullScript, "\uFEFF"))
	for line := range strings.SplitSeq(norm, "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "@SENSITIVE:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(t, "@SENSITIVE:"))
		rest = strings.Trim(rest, "[]")
		for part := range strings.SplitSeq(rest, ",") {
			v := strings.Trim(strings.TrimSpace(part), "'\"")
			if v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func detectCallCycles(graph map[string][]string, canonical map[string]string) []StaticFinding {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)

	nodes := make([]string, 0, len(graph))
	for k := range graph {
		nodes = append(nodes, k)
	}
	slices.Sort(nodes)

	color := make(map[string]int, len(graph))
	var path []string
	var findings []StaticFinding
	reportedCycles := make(map[string]struct{})

	var dfs func(u string)
	dfs = func(u string) {
		color[u] = visiting
		path = append(path, u)
		for _, v := range graph[u] {
			if _, isSubflow := canonical[v]; !isSubflow {
				continue
			}
			switch color[v] {
			case visiting:
				idx := slices.Index(path, v)
				if idx >= 0 {
					cycleNodes := append(slices.Clone(path[idx:]), v)
					pretty := make([]string, len(cycleNodes))
					for i, k := range cycleNodes {
						if name, ok := canonical[k]; ok {
							pretty[i] = name
						} else {
							pretty[i] = k
						}
					}
					sig := strings.Join(pretty, " -> ")
					if _, dup := reportedCycles[sig]; !dup {
						reportedCycles[sig] = struct{}{}
						findings = append(findings, StaticFinding{
							RuleID:  "subflow-recursion",
							Unit:    pretty[0],
							Message: fmt.Sprintf("recursión detectada entre subflows: %s", sig),
						})
					}
				}
			case unvisited:
				dfs(v)
			}
		}
		path = path[:len(path)-1]
		color[u] = visited
	}

	for _, n := range nodes {
		if color[n] == unvisited {
			dfs(n)
		}
	}
	return findings
}
