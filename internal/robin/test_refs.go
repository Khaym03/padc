package robin

import (
	"strings"
)

// TestSubflowCall represents an External.RunTestSubflow or External.RunTestFlow call inside a PAD test case script.
type TestSubflowCall struct {
	Line        int    `json:"line"`
	ActionID    string `json:"action_id"`
	FlowID      string `json:"flow_id"`
	FlowName    string `json:"flow_name,omitempty"`
	SubFlowName string `json:"subflow_name,omitempty"`
}

// ExtractTestSubflowCalls finds all External.RunTestSubflow and External.RunTestFlow statements
// along with their immediately preceding @@flowname / @@subflowname annotations.
func ExtractTestSubflowCalls(script string) []TestSubflowCall {
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	var calls []TestSubflowCall
	state := quoteNone
	lastFlowName := ""
	lastSubflowName := ""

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
		if strings.HasPrefix(trimmed, "@@") {
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "@@flowname:") {
				if _, after, ok := strings.Cut(trimmed, ":"); ok {
					val := strings.TrimSpace(after)
					if strings.HasPrefix(val, "'") {
						lastFlowName, _ = readRobinString(val, 0)
					}
				}
				continue
			}
			if strings.HasPrefix(lower, "@@subflowname:") {
				if _, after, ok := strings.Cut(trimmed, ":"); ok {
					val := strings.TrimSpace(after)
					if strings.HasPrefix(val, "'") {
						lastSubflowName, _ = readRobinString(val, 0)
					}
				}
				continue
			}
			continue
		}

		stmt := trimmed
		if after, ok := strings.CutPrefix(stmt, "DISABLE "); ok {
			stmt = strings.TrimSpace(after)
		}

		var actionID string
		switch {
		case strings.HasPrefix(stmt, "External.RunTestSubflow ") || stmt == "External.RunTestSubflow":
			actionID = "External.RunTestSubflow"
		case strings.HasPrefix(stmt, "External.RunTestFlow ") || stmt == "External.RunTestFlow":
			actionID = "External.RunTestFlow"
		}
		if actionID != "" {
			flowID := extractNamedQuotedParam(stmt, "FlowId:")
			subflowName := extractNamedQuotedParam(stmt, "SubFlowName:")
			if subflowName == "" {
				subflowName = lastSubflowName
			}
			calls = append(calls, TestSubflowCall{
				Line:        lineNum,
				ActionID:    actionID,
				FlowID:      flowID,
				FlowName:    lastFlowName,
				SubFlowName: subflowName,
			})
		}
		lastFlowName = ""
		lastSubflowName = ""
	}

	return calls
}

// IsTestScript reports whether script appears to be a Power Automate Desktop test case.
func IsTestScript(script string) bool {
	if len(ExtractTestSubflowCalls(script)) > 0 {
		return true
	}
	normalized := normalizeNewlines(strings.TrimPrefix(script, "\uFEFF"))
	state := quoteNone
	for line := range strings.SplitSeq(normalized, "\n") {
		startsInStr := state != quoteNone
		state = scanLineQuoteState(line, state)
		if startsInStr {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "DISABLE "); ok {
			trimmed = strings.TrimSpace(after)
		}
		if strings.HasPrefix(trimmed, "Testing.Assert ") || trimmed == "Testing.Assert" {
			return true
		}
	}
	return false
}
