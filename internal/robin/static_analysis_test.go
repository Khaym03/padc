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

func TestBlockErrorIfPropertyAccess(t *testing.T) {
	badCode := strings.Join([]string{
		"BLOCK",
		"ON BLOCK ERROR",
		"    SET Failed TO True",
		"END",
		"    IF IsNotEmpty(PrimaryEmailObj['mail_to']) THEN",
		"        SET HasMail TO True",
		"    END",
		"END",
	}, "\n")

	diags := AnalyzeFlowDiagnostics(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: badCode},
		},
	}, map[string]string{"main": "Main.robin"})

	found := false
	for _, d := range diags {
		if d.Rule == "block-error-if-property-access" {
			found = true
			if d.Line != 5 {
				t.Errorf("expected line 5, got %d (%+v)", d.Line, d)
			}
			if d.Suggestion == "" {
				t.Errorf("expected suggestion to be propagated to Diagnostic, got %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("expected block-error-if-property-access diagnostic, got: %+v", diags)
	}

	safeCode := strings.Join([]string{
		"BLOCK",
		"ON BLOCK ERROR",
		"    SET Failed TO True",
		"END",
		"    SET Tmp TO Cfg['paths']['ttl']",
		"    IF IsNotEmpty(Tmp) THEN",
		"        SET HasTtl TO True",
		"    END",
		"END",
	}, "\n")

	safeFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: safeCode},
		},
	})
	for _, f := range safeFindings {
		if f.RuleID == "block-error-if-property-access" {
			t.Fatalf("did NOT expect block-error-if-property-access when extracted to SET first, got: %+v", f)
		}
	}

	appmaskCode := strings.Join([]string{
		"BLOCK",
		"ON BLOCK ERROR",
		"    SET Failed TO True",
		"END",
		"    IF (UIAutomation.IfWindow.IsOpen Element: appmask['Win']['Btn']) THEN",
		"        SET Open TO True",
		"    END",
		"END",
	}, "\n")

	appmaskFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: appmaskCode},
		},
	})
	for _, f := range appmaskFindings {
		if f.RuleID == "block-error-if-property-access" {
			t.Fatalf("did NOT expect block-error-if-property-access for appmask selector, got: %+v", f)
		}
	}
}

func TestEmptyObjectPropertyRead_CrossSubflowOutput(t *testing.T) {
	sfSendBad := strings.Join([]string{
		"Variables.ConvertJsonToCustomObject Json: $'''{}''' CustomObject=> PendingEmailObj",
		"IF Skip = True THEN",
		"    EXIT FUNCTION",
		"END",
		"SET PendingEmailObj TO { 'mail_to': 'a@b.com' }",
		"Logging.LogMessage Message: $'''sent'''",
	}, "\n")

	mainCode := strings.Join([]string{
		"CALL SF_Send PendingEmailObj=> PrimaryEmailObj",
		"IF IsNotEmpty(PrimaryEmailObj['mail_to']) THEN",
		"    Logging.LogMessage Message: PrimaryEmailObj['mail_to']",
		"END",
	}, "\n")

	badFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: mainCode},
			{Name: "SF_Send", IsLocal: true, OutputParams: []string{"PendingEmailObj"}, Code: sfSendBad},
		},
	})
	found := false
	for _, f := range badFindings {
		if f.RuleID == "empty-object-property-read" {
			found = true
			if f.Unit != "Main" || f.Line != 2 {
				t.Errorf("unexpected unit/line: %+v", f)
			}
			if !strings.Contains(f.Suggestion, "SET PendingEmailObj TO { 'mail_to': '' }") {
				t.Errorf("expected suggestion mentioning PendingEmailObj default init, got: %+v", f)
			}
		}
	}
	if !found {
		t.Fatalf("expected empty-object-property-read, got: %+v", badFindings)
	}

	sfSendGood := strings.Join([]string{
		"SET PendingEmailObj TO { 'mail_to': '' }",
		"IF Skip = True THEN",
		"    EXIT FUNCTION",
		"END",
		"SET PendingEmailObj TO { 'mail_to': 'a@b.com' }",
		"Logging.LogMessage Message: $'''sent'''",
	}, "\n")

	goodFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: mainCode},
			{Name: "SF_Send", IsLocal: true, OutputParams: []string{"PendingEmailObj"}, Code: sfSendGood},
		},
	})
	for _, f := range goodFindings {
		if f.RuleID == "empty-object-property-read" {
			t.Fatalf("did NOT expect empty-object-property-read with default key init, got: %+v", f)
		}
	}
}

func TestEmptyObjectPropertyRead_CrossSubflowInput(t *testing.T) {
	callerBad := strings.Join([]string{
		"SET MatchedMeta TO { }",
		"IF Found = True THEN",
		"    SET MatchedMeta TO { 'name': 'oc.xlsx' }",
		"END",
		"CALL SF_Claim PreloadedMeta: MatchedMeta",
	}, "\n")

	sfClaim := strings.Join([]string{
		"IF IsNotEmpty(PreloadedMeta['name']) THEN",
		"    Logging.LogMessage Message: PreloadedMeta['name']",
		"END",
		"Logging.LogMessage Message: $'''done'''",
		"Logging.LogMessage Message: $'''ok'''",
	}, "\n")

	badFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: callerBad},
			{Name: "SF_Claim", IsLocal: true, InputParams: []string{"PreloadedMeta"}, Code: sfClaim},
		},
	})
	found := false
	for _, f := range badFindings {
		if f.RuleID == "empty-object-property-read" && f.Unit == "SF_Claim" && f.Line == 1 {
			found = true
			if !strings.Contains(f.Message, "PreloadedMeta") || !strings.Contains(f.Message, "name") {
				t.Errorf("unexpected message: %+v", f)
			}
		}
	}
	if !found {
		t.Fatalf("expected empty-object-property-read on SF_Claim line 1, got: %+v", badFindings)
	}

	callerGood := strings.Join([]string{
		"SET MatchedMeta TO { 'name': '' }",
		"IF Found = True THEN",
		"    SET MatchedMeta TO { 'name': 'oc.xlsx' }",
		"END",
		"CALL SF_Claim PreloadedMeta: MatchedMeta",
	}, "\n")

	goodFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: callerGood},
			{Name: "SF_Claim", IsLocal: true, InputParams: []string{"PreloadedMeta"}, Code: sfClaim},
		},
	})
	for _, f := range goodFindings {
		if f.RuleID == "empty-object-property-read" {
			t.Fatalf("did NOT expect empty-object-property-read with default key init, got: %+v", f)
		}
	}
}

func TestEmptyObjectPropertyRead_GuardedNoFalsePositive(t *testing.T) {
	sfLoad := strings.Join([]string{
		"SET ConfigError TO $''''''",
		"Variables.ConvertJsonToCustomObject Json: $'''{}''' CustomObject=> Cfg",
		"IF Missing = True THEN",
		"    SET ConfigError TO $'''missing config'''",
		"    EXIT FUNCTION",
		"END",
		"SET Cfg TO { 'x': '1' }",
		"Logging.LogMessage Message: $'''loaded'''",
	}, "\n")

	sfClaim := strings.Join([]string{
		"SET ClaimedOk TO False",
		"Variables.ConvertJsonToCustomObject Json: $'''{}''' CustomObject=> ClaimRecord",
		"IF Valid = False THEN",
		"    EXIT FUNCTION",
		"END",
		"SET ClaimRecord TO { 'id': '42' }",
		"SET ClaimedOk TO True",
	}, "\n")

	mainCode := strings.Join([]string{
		"CALL SF_Load Cfg=> Cfg ConfigError=> ConfigError",
		"IF IsNotEmpty(ConfigError) THEN",
		"    GOTO OnFatal",
		"END",
		"IF IsNotEmpty(Cfg['x']) THEN",
		"    Logging.LogMessage Message: Cfg['x']",
		"END",
		"CALL SF_Claim ClaimedOk=> ItemClaimed ClaimRecord=> ClaimRec",
		"IF ItemClaimed = True THEN",
		"    IF IsNotEmpty(ClaimRec['id']) THEN",
		"        Logging.LogMessage Message: ClaimRec['id']",
		"    END",
		"END",
		"SET LocalObj TO {}",
		"SET LocalObj TO { 'k': 'v' }",
		"IF IsNotEmpty(LocalObj['k']) THEN",
		"    Logging.LogMessage Message: LocalObj['k']",
		"END",
		"LABEL OnFatal",
		"Logging.LogMessage Message: $'''end'''",
	}, "\n")

	findings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: mainCode},
			{Name: "SF_Load", IsLocal: true, OutputParams: []string{"Cfg", "ConfigError"}, Code: sfLoad},
			{Name: "SF_Claim", IsLocal: true, OutputParams: []string{"ClaimedOk", "ClaimRecord"}, Code: sfClaim},
		},
	})
	for _, f := range findings {
		if f.RuleID == "empty-object-property-read" {
			t.Fatalf("did NOT expect empty-object-property-read on guarded/reassigned objects, got: %+v", f)
		}
	}

	// Intra-unit unguarded empty object must still trigger.
	intraBad := strings.Join([]string{
		"Variables.ConvertJsonToCustomObject Json: $'''{}''' CustomObject=> Obj",
		"IF IsNotEmpty(Obj['k']) THEN",
		"    Logging.LogMessage Message: Obj['k']",
		"END",
	}, "\n")
	intraFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{
			{Name: "Main", IsMain: true, Code: intraBad},
		},
	})
	foundIntra := false
	for _, f := range intraFindings {
		if f.RuleID == "empty-object-property-read" && f.Unit == "Main" && f.Line == 2 {
			foundIntra = true
		}
	}
	if !foundIntra {
		t.Fatalf("expected intra-unit empty-object-property-read, got: %+v", intraFindings)
	}
}

func TestAnalyzeFlowWaitCountIgnoresEventWaits(t *testing.T) {
	// 6 fixed WAITs + 12 event-driven WAIT (...) must NOT trigger wait-count.
	var mixed []string
	for range 6 {
		mixed = append(mixed, "WAIT 2")
	}
	for range 4 {
		mixed = append(mixed,
			"WAIT (WebAutomation.WaitForWebPageContent.WebPageToContainText BrowserInstance: Browser Text: $'''OK''') FOR 30",
			"WAIT (File.WaitForFile.Created File: $'''C:\\tmp\\out.xlsx''') FOR 30",
			"WAIT (UIAutomation.WaitForWindow.ToOpen Window: appmask['Win']) FOR 30",
		)
	}
	mixedFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{{Name: "Main", IsMain: true, Code: strings.Join(mixed, "\n")}},
	})
	for _, f := range mixedFindings {
		if f.RuleID == "wait-count" {
			t.Fatalf("did NOT expect wait-count for 6 fixed + 12 event waits, got: %+v", f)
		}
	}

	// 11 fixed WAITs MUST trigger wait-count.
	var blind []string
	for range 11 {
		blind = append(blind, "WAIT 1")
	}
	blindFindings := AnalyzeFlow(FlowAnalysisInput{
		Units: []AnalysisUnit{{Name: "Main", IsMain: true, Code: strings.Join(blind, "\n")}},
	})
	found := false
	for _, f := range blindFindings {
		if f.RuleID == "wait-count" {
			found = true
			if !strings.Contains(f.Message, "11") || !strings.Contains(f.Message, "fijas") {
				t.Errorf("unexpected wait-count message: %q", f.Message)
			}
		}
	}
	if !found {
		t.Fatalf("expected wait-count for 11 fixed waits, got: %+v", blindFindings)
	}
}
