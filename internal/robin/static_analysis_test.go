package robin

import (
	"slices"
	"strings"
	"testing"
)

func TestAnalyzeFlowDetectsMicrosoftStaticAnalysisRules(t *testing.T) {
	manyArgs := make([]string, 26)
	for i := range manyArgs {
		manyArgs[i] = "Arg"
	}
	manyArgs[0] = "Variable_Con_Nombre_Extremadamente_Largo_Que_Supera_Cuarenta_Chars"

	subBad := strings.Join([]string{
		"SET Esta_Variable_Supera_Claramente_Los_Cuarenta_Caracteres TO 1",
		"IF A = 1 THEN",
		"ELSE",
		"    SET B TO 2",
		"END",
		"IF L1 = 1 THEN",
		"    IF L2 = 1 THEN",
		"        IF L3 = 1 THEN",
		"            IF L4 = 1 THEN",
		"                IF L5 = 1 THEN",
		"                    IF L6 = 1 THEN",
		"                        SET Deep TO True",
		"                    END",
		"                END",
		"            END",
		"        END",
		"    END",
		"END",
		"ON BLOCK ERROR",
		"END",
		"Web.InvokeWebService Url: $'''https://x''' Password: $'''SuperSecret123''' Response=> UnusedResp",
		"    ON ERROR REPEAT 2 TIMES WAIT 2",
		"    ON ERROR",
		"    END",
		"SET ApiPassword TO $'''abc'''",
		"LOOP WHILE True",
		"    SET Tick TO 1",
		"END",
		"WAIT 700",
		"CALL SubTiny",
		"EXIT FUNCTION",
		"SET DeadCode TO 1",
	}, "\n")

	subTiny := strings.Join([]string{
		"SET X TO 1",
		"CALL SubBad",
	}, "\n")

	// Add 10 extra WAITs + 45 SETs in Main (>50 actions): Main must trigger wait-count,
	// but must NOT trigger max-subflow-actions (that rule only applies to non-Main subflows).
	var mainLines []string
	for range 10 {
		mainLines = append(mainLines, "WAIT 1")
	}
	for range 45 {
		mainLines = append(mainLines, "SET Counter TO Counter + 1")
	}
	mainLines = append(mainLines, "CALL SubBad", "CALL SubLarge")

	var subLargeLines []string
	subLargeLines = append(subLargeLines, "SET Acc TO 0")
	for range 51 {
		subLargeLines = append(subLargeLines, "SET Acc TO Acc + 1")
	}
	subLargeLines = append(subLargeLines, "Logging.LogMessage Message: Acc")

	flowArgs := make([]FlowArgInfo, len(manyArgs))
	for i, n := range manyArgs {
		flowArgs[i] = FlowArgInfo{Name: n, Direction: "Input", HasDefaultValue: i != 1}
	}

	findings := AnalyzeFlow(FlowAnalysisInput{
		Arguments: flowArgs,
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: strings.Join(mainLines, "\n")},
			{Name: "SubBad", IsMain: false, Code: subBad},
			{Name: "SubTiny", IsMain: false, Code: subTiny},
			{Name: "SubLarge", IsMain: false, Code: strings.Join(subLargeLines, "\n")},
			{Name: "SubOrphan", IsMain: false, Code: "SET A TO 1\nSET B TO A\nSET C TO B\nSET D TO C\nSET E TO D\nLogging.LogMessage Message: E\n"},
		},
	})

	gotRules := make([]string, 0, len(findings))
	for _, f := range findings {
		if f.RuleID == "max-subflow-actions" && f.Unit == "Main" {
			t.Errorf("max-subflow-actions must not trigger on Main, got: %+v", f)
		}
		gotRules = append(gotRules, f.RuleID)
	}

	expectedRules := []string{
		"io-threshold",
		"variable-length",
		"input-default-values",
		"incomplete-if",
		"nested-if",
		"empty-on-block-error",
		"empty-on-error",
		"unsafe-password",
		"unused-variable",
		"infinite-loop",
		"immense-wait",
		"unreached-actions",
		"not-needed-subflow",
		"max-subflow-actions",
		"unused-subflow",
		"wait-count",
		"subflow-recursion",
	}
	for _, want := range expectedRules {
		if !slices.Contains(gotRules, want) {
			t.Errorf("expected rule %q to trigger, got findings: %+v", want, findings)
		}
	}
}

func TestAnalyzeFlowCleanFlowProducesZeroFindings(t *testing.T) {
	subClean := strings.Join([]string{
		"SET Attempt TO 0",
		"SET Done TO False",
		"IF IsReady = False THEN",
		"    SET ErrMsg TO $'''Not ready'''",
		"    Logging.LogMessage Message: ErrMsg",
		"    EXIT FUNCTION",
		"END",
		"LOOP WHILE Attempt < 3 AND Done = False",
		"    SET Attempt TO Attempt + 1",
		"    SET Done TO True",
		"END",
	}, "\n")

	findings := AnalyzeFlow(FlowAnalysisInput{
		ArgNames: []string{"InConfigPath", "OutResult"},
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: "CALL SF_01_Run\n"},
			{Name: "SF_01_Run", IsMain: false, Code: subClean},
		},
	})
	if len(findings) != 0 {
		t.Fatalf("expected 0 findings on clean flow, got: %+v", findings)
	}
}
