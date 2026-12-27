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

func hasUnusedFinding(findings []StaticFinding, unit, name string) bool {
	wantQuoted := `"` + name + `"`
	for _, f := range findings {
		if f.RuleID == "unused-variable" && f.Unit == unit && strings.Contains(f.Message, wantQuoted) {
			return true
		}
	}
	return false
}

func TestAnalyzeFlowScopeAwareUnusedVariables(t *testing.T) {
	mainCode := strings.Join([]string{
		"SET SharedVar TO $'''hello'''",
		"SET OnlyLocalName TO $'''used-in-main'''",
		"Logging.LogMessage Message: OnlyLocalName",
		"CALL SF_Local InUsed: $'''a''' InUnused: $'''b''' OutResult=> IgnoredOut",
		"CALL SF_Local2 InVal: $'''x'''",
		"CALL SF_Global",
		"SET MultiAssign TO $''''''",
		"SET MultiAssign TO $'''abc'''",
		"SET MentionedInText TO $'''ok'''",
		"SET PlainText TO $'''MentionedInText is just literal text'''",
		"SET InterpUsed TO $'''val'''",
		"Logging.LogMessage Message: $'''value=%InterpUsed% %GLOBAL.FromLocal%'''",
		"SET FromLocal TO $'''init'''",
		"Logging.LogMessage Message: PlainText",
		"Logging.LogMessage Message: UsedFlowIn",
		"SET GlobalReadBySub TO $'''g'''",
	}, "\n")

	localSub := strings.Join([]string{
		"SET OnlyLocalName TO $'''unused-in-local'''",
		"SET OutResult TO InUsed",
		"CALL SF_Helper Out=> Out",
		"SET x TO GLOBAL.SharedVar",
		"SET GLOBAL.FromLocal TO x",
		"SET y TO $'''done'''",
		"Logging.LogMessage Message: y",
	}, "\n")

	localSub2 := strings.Join([]string{
		"SET LocalTmp TO InVal",
		"Logging.LogMessage Message: LocalTmp",
		"SET a1 TO 1",
		"SET a2 TO 2",
		"SET a3 TO 3",
		"Logging.LogMessage Message: $'''%a1%%a2%%a3%'''",
	}, "\n")

	globalSub := strings.Join([]string{
		"Logging.LogMessage Message: GlobalReadBySub",
		"SET g1 TO 1",
		"SET g2 TO 2",
		"SET g3 TO 3",
		"Logging.LogMessage Message: $'''%g1%%g2%%g3%'''",
	}, "\n")

	helperSub := strings.Join([]string{
		"SET Out TO $'''ok'''",
		"SET h1 TO 1",
		"SET h2 TO 2",
		"SET h3 TO 3",
		"Logging.LogMessage Message: $'''%h1%%h2%%h3%'''",
	}, "\n")

	findings := AnalyzeFlow(FlowAnalysisInput{
		Arguments: []FlowArgInfo{
			{Name: "UsedFlowIn", Direction: "Input", HasDefaultValue: true},
			{Name: "UnusedFlowIn", Direction: "Input", HasDefaultValue: true},
		},
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: mainCode},
			{Name: "SF_Local", IsLocal: true, InputParams: []string{"InUsed", "InUnused"}, OutputParams: []string{"OutResult"}, Code: localSub},
			{Name: "SF_Local2", IsLocal: true, InputParams: []string{"InVal"}, Code: localSub2},
			{Name: "SF_Global", IsLocal: false, Code: globalSub},
			{Name: "SF_Helper", IsLocal: true, OutputParams: []string{"Out"}, Code: helperSub},
		},
	})

	// Must be flagged:
	for _, want := range []struct {
		unit string
		name string
	}{
		{"SF_Local", "OnlyLocalName"}, // Read in Main, NOT in SF_Local.
		{"Main", "MultiAssign"},       // Assigned twice, never read.
		{"Main", "IgnoredOut"},        // CALL output never read.
		{"SF_Local", "Out"},           // CALL output sharing parameter name, never read.
		{"Main", "MentionedInText"},   // Only appears as plain text inside $'''...'''.
		{"SF_Local", "InUnused"},      // Unused local subflow input parameter.
		{"(flow)", "UnusedFlowIn"},    // Unused flow @INPUT argument.
	} {
		if !hasUnusedFinding(findings, want.unit, want.name) {
			t.Errorf("expected unused-variable for %s.%s, got findings: %+v", want.unit, want.name, findings)
		}
	}

	// Must NOT be flagged:
	for _, notWant := range []struct {
		unit string
		name string
	}{
		{"Main", "OnlyLocalName"},   // Read in Main.
		{"Main", "SharedVar"},       // Read via GLOBAL.SharedVar in SF_Local.
		{"Main", "GlobalReadBySub"}, // Read in global SF_Global.
		{"Main", "InterpUsed"},      // Read inside %InterpUsed% in $'''...'''.
		{"Main", "PlainText"},       // Read in Logging.LogMessage.
		{"Main", "FromLocal"},       // Read via %GLOBAL.FromLocal%.
		{"SF_Local", "OutResult"},   // Output param of SF_Local.
		{"SF_Local", "InUsed"},      // Read in SET OutResult TO InUsed.
		{"SF_Helper", "Out"},        // Output param of SF_Helper.
		{"(flow)", "UsedFlowIn"},    // Read in Main.
	} {
		if hasUnusedFinding(findings, notWant.unit, notWant.name) {
			t.Errorf("did NOT expect unused-variable for %s.%s, got findings: %+v", notWant.unit, notWant.name, findings)
		}
	}
}
