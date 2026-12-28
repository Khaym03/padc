package service

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

// Test status and status_source constants.
const (
	TestStatusPassed         = "passed"
	TestStatusFailed         = "failed"
	TestStatusPassedInferred = "passed_inferred"
	TestStatusNeverRun       = "never_run"
	TestStatusTriggered      = "triggered"
	TestStatusTimeout        = "timeout"
	TestStatusError          = "error"

	TestSourceResultJSON = "test_result_json"
	TestSourceRunsGif    = "pad_runs_gif"
	TestSourceRunsHeur   = "pad_runs_heuristic"
	TestSourceNone       = "none"
)

const (
	defaultTestTimeout        = 90 * time.Second
	defaultTestPollInterval   = 500 * time.Millisecond
	defaultTestSettleDuration = 8 * time.Second
)

// TestListRequest filters discovered PAD test cases.
type TestListRequest struct {
	Filter     string
	OutDir     string
	ResultsDir string
	ScriptsDir string
}

// TestCaseInfo summarizes a discovered PAD test case and its latest known execution status.
type TestCaseInfo struct {
	TestName        string                    `json:"test_name"`
	TestID          string                    `json:"test_id"`
	TargetFlowID    string                    `json:"target_flow_id,omitempty"`
	TargetFlowName  string                    `json:"target_flow_name,omitempty"`
	TargetSubflows  []string                  `json:"target_subflows,omitempty"`
	MissingSubflows []string                  `json:"missing_subflows,omitempty"`
	Lines           int                       `json:"lines"`
	ModTime         string                    `json:"mod_time"`
	HasReporter     bool                      `json:"has_reporter"`
	Status          string                    `json:"status"`
	StatusSource    string                    `json:"status_source"`
	LatestResult    *workspace.TestResultFile `json:"latest_result,omitempty"`
	LatestRun       *workspace.LocalRunInfo   `json:"latest_run,omitempty"`
}

// TestListReport holds all discovered PAD test cases matching a query.
type TestListReport struct {
	ResultsDir string         `json:"results_dir"`
	Tests      []TestCaseInfo `json:"tests"`
}

// TestRunRequest configures launching and waiting on one or more PAD test cases.
type TestRunRequest struct {
	Target         string
	OutDir         string
	ResultsDir     string
	ScriptsDir     string
	Wait           bool
	Timeout        time.Duration
	PollInterval   time.Duration
	SettleDuration time.Duration
}

// TestRunOutcome captures the result of running a single PAD test case.
type TestRunOutcome struct {
	TestName     string                    `json:"test_name"`
	TestID       string                    `json:"test_id"`
	TargetFlowID string                    `json:"target_flow_id,omitempty"`
	Status       string                    `json:"status"`
	StatusSource string                    `json:"status_source"`
	DurationSec  float64                   `json:"duration_sec,omitempty"`
	Result       *workspace.TestResultFile `json:"result,omitempty"`
	Run          *workspace.LocalRunInfo   `json:"run,omitempty"`
	Error        string                    `json:"error,omitempty"`
	Hint         string                    `json:"hint,omitempty"`
}

// TestRunReport aggregates the outcome of running one or more PAD test cases.
type TestRunReport struct {
	ResultsDir     string           `json:"results_dir"`
	Passed         bool             `json:"passed"`
	Total          int              `json:"total"`
	PassedCount    int              `json:"passed_count"`
	FailedCount    int              `json:"failed_count"`
	TimeoutCount   int              `json:"timeout_count"`
	TriggeredCount int              `json:"triggered_count"`
	Results        []TestRunOutcome `json:"results"`
}

// TestScaffoldRequest configures generating a paste-ready PAD test case script for a subflow.
type TestScaffoldRequest struct {
	Flow       string
	Subflow    string
	TestName   string
	OutDir     string
	ResultsDir string
	Clip       bool
}

// TestScaffoldResult contains the generated Robin test case script and validation summary.
type TestScaffoldResult struct {
	TestName     string             `json:"test_name"`
	FlowName     string             `json:"flow_name"`
	FlowID       string             `json:"flow_id"`
	SubflowName  string             `json:"subflow_name"`
	ResultsDir   string             `json:"results_dir"`
	ResultPath   string             `json:"result_path"`
	Robin        string             `json:"robin"`
	Copied       bool               `json:"copied"`
	InputParams  []string           `json:"input_params,omitempty"`
	OutputParams []string           `json:"output_params,omitempty"`
	CheckErrors  int                `json:"check_errors"`
	Diagnostics  []robin.Diagnostic `json:"diagnostics,omitempty"`
}

// ListTests discovers local PAD test cases and computes their latest status from
// ~/.padc/test-results/<name>.json or Console\Scripts\<FlowGUID>\Runs artifacts.
func (s *Service) ListTests(req TestListRequest) (TestListReport, error) {
	outHint := s.effectiveFlowsDir(req.OutDir)
	resultsDir := s.effectiveTestResultsDir(req.ResultsDir)
	scriptsDir := s.effectiveScriptsDir(req.ScriptsDir)

	snaps, err := s.discoverFiltered(outHint, "")
	if err != nil {
		return TestListReport{}, err
	}

	type flowSubIndex struct {
		name     string
		subflows map[string]struct{}
	}
	flowsByID := make(map[string]flowSubIndex)
	for _, snap := range snaps {
		if snap.Kind == workspace.KindTestCase {
			continue
		}
		parsed := robin.Parse(snap.Script)
		subs := make(map[string]struct{}, len(parsed.Subflows))
		for _, sf := range parsed.Subflows {
			subs[strings.ToLower(strings.TrimSpace(sf.Name))] = struct{}{}
		}
		flowsByID[strings.ToLower(strings.TrimSpace(snap.FlowID))] = flowSubIndex{
			name:     snap.FlowName,
			subflows: subs,
		}
	}

	filter := strings.ToLower(strings.TrimSpace(req.Filter))
	tests := make([]TestCaseInfo, 0)

	for _, snap := range snaps {
		if snap.Kind != workspace.KindTestCase {
			continue
		}
		targetName := snap.TargetFlowName
		if idx, ok := flowsByID[strings.ToLower(strings.TrimSpace(snap.TargetFlowID))]; ok && targetName == "" {
			targetName = idx.name
		}
		if filter != "" && !matchesTestFilter(snap, targetName, filter) {
			continue
		}

		var missing []string
		if idx, ok := flowsByID[strings.ToLower(strings.TrimSpace(snap.TargetFlowID))]; ok {
			for _, sf := range snap.TargetSubflows {
				if _, exists := idx.subflows[strings.ToLower(strings.TrimSpace(sf))]; !exists {
					missing = append(missing, sf)
				}
			}
		}

		hasReporter := scriptHasTestReporter(snap.Script)
		latestRes, _ := workspace.LoadTestResult(resultsDir, snap.FlowName, snap.FlowID)
		latestRun, _ := workspace.LatestLocalRun(scriptsDir, snap.FlowID)

		status, source := computeTestStatus(latestRes, latestRun)
		tests = append(tests, TestCaseInfo{
			TestName:        snap.FlowName,
			TestID:          snap.FlowID,
			TargetFlowID:    snap.TargetFlowID,
			TargetFlowName:  targetName,
			TargetSubflows:  snap.TargetSubflows,
			MissingSubflows: missing,
			Lines:           countLines(snap.Script),
			ModTime:         snap.ModTime.UTC().Format(time.RFC3339),
			HasReporter:     hasReporter,
			Status:          status,
			StatusSource:    source,
			LatestResult:    latestRes,
			LatestRun:       latestRun,
		})
	}

	slices.SortFunc(tests, func(a, b TestCaseInfo) int {
		if c := strings.Compare(strings.ToLower(a.TestName), strings.ToLower(b.TestName)); c != 0 {
			return c
		}
		return strings.Compare(a.TestID, b.TestID)
	})

	return TestListReport{
		ResultsDir: resultsDir,
		Tests:      tests,
	}, nil
}

func matchesTestFilter(snap workspace.FlowSnapshot, targetName, filter string) bool {
	if strings.Contains(strings.ToLower(snap.FlowName), filter) ||
		strings.Contains(strings.ToLower(snap.FlowID), filter) ||
		strings.Contains(strings.ToLower(snap.TargetFlowID), filter) ||
		strings.Contains(strings.ToLower(targetName), filter) {
		return true
	}
	for _, sf := range snap.TargetSubflows {
		if strings.Contains(strings.ToLower(sf), filter) {
			return true
		}
	}
	return false
}

func scriptHasTestReporter(script string) bool {
	low := strings.ToLower(script)
	return strings.Contains(low, "test-results") && strings.Contains(low, "file.writetext")
}

func computeTestStatus(res *workspace.TestResultFile, run *workspace.LocalRunInfo) (status, source string) {
	if res != nil && (run == nil || !res.FileModTime.Before(run.StartedAt.Add(-5*time.Second))) {
		return res.Status, TestSourceResultJSON
	}
	if run != nil {
		if run.ErrorGifPath != "" {
			return TestStatusFailed, TestSourceRunsGif
		}
		return TestStatusPassedInferred, TestSourceRunsHeur
	}
	return TestStatusNeverRun, TestSourceNone
}

// RunTests launches matching PAD test case(s) via ms-powerautomate:// and optionally waits
// for a fresh local JSON result or PAD Runs artifact.
func (s *Service) RunTests(ctx context.Context, req TestRunRequest) (TestRunReport, error) {
	listRep, err := s.ListTests(TestListRequest{
		Filter:     req.Target,
		OutDir:     req.OutDir,
		ResultsDir: req.ResultsDir,
		ScriptsDir: req.ScriptsDir,
	})
	if err != nil {
		return TestRunReport{}, err
	}
	if len(listRep.Tests) == 0 {
		if strings.TrimSpace(req.Target) != "" {
			return TestRunReport{}, fmt.Errorf("no PAD test cases matched %q", req.Target)
		}
		return TestRunReport{}, fmt.Errorf("no PAD test cases discovered")
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultTestTimeout
	}
	poll := req.PollInterval
	if poll <= 0 {
		poll = defaultTestPollInterval
	}
	settle := req.SettleDuration
	if settle <= 0 {
		settle = defaultTestSettleDuration
	}

	resultsDir := listRep.ResultsDir
	scriptsDir := s.effectiveScriptsDir(req.ScriptsDir)

	report := TestRunReport{
		ResultsDir: resultsDir,
		Total:      len(listRep.Tests),
		Results:    make([]TestRunOutcome, 0, len(listRep.Tests)),
	}

	for _, tc := range listRep.Tests {
		outcome := s.runOneTest(ctx, tc, resultsDir, scriptsDir, req.Wait, timeout, poll, settle)
		switch outcome.Status {
		case TestStatusPassed, TestStatusPassedInferred:
			report.PassedCount++
		case TestStatusFailed, TestStatusError:
			report.FailedCount++
		case TestStatusTimeout:
			report.TimeoutCount++
		case TestStatusTriggered:
			report.TriggeredCount++
		}
		report.Results = append(report.Results, outcome)
	}

	report.Passed = report.Total > 0 && report.FailedCount == 0 && report.TimeoutCount == 0
	return report, nil
}

func (s *Service) runOneTest(
	ctx context.Context,
	tc TestCaseInfo,
	resultsDir, scriptsDir string,
	wait bool,
	timeout, poll, settle time.Duration,
) TestRunOutcome {
	outcome := TestRunOutcome{
		TestName:     tc.TestName,
		TestID:       tc.TestID,
		TargetFlowID: tc.TargetFlowID,
		StatusSource: TestSourceNone,
	}

	var beforeResultMod time.Time
	if tc.LatestResult != nil {
		beforeResultMod = tc.LatestResult.FileModTime
	}
	beforeRunID := ""
	if tc.LatestRun != nil {
		beforeRunID = tc.LatestRun.RunID
	}

	startedAt := time.Now()
	if err := s.launchWorkflow(tc.TestID); err != nil {
		outcome.Status = TestStatusError
		outcome.Error = err.Error()
		return outcome
	}

	if !wait {
		outcome.Status = TestStatusTriggered
		return outcome
	}

	const reporterHint = "Add the padc test-results reporter block (see: padc test scaffold) to capture exact Assert messages locally."
	deadline := startedAt.Add(timeout)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	var seenNewRunID string
	var seenNewRunAt time.Time

	checkOnce := func() (done bool) {
		if res, err := workspace.LoadTestResult(resultsDir, tc.TestName, tc.TestID); err == nil && res != nil {
			if res.FileModTime.After(beforeResultMod) && !res.FileModTime.Before(startedAt.Add(-1*time.Second)) {
				outcome.Status = res.Status
				outcome.StatusSource = TestSourceResultJSON
				outcome.Result = res
				outcome.DurationSec = time.Since(startedAt).Seconds()
				if run, err := workspace.LatestLocalRun(scriptsDir, tc.TestID); err == nil && run != nil && run.RunID != beforeRunID {
					outcome.Run = run
				}
				return true
			}
		}

		if run, err := workspace.LatestLocalRun(scriptsDir, tc.TestID); err == nil && run != nil {
			if run.RunID != beforeRunID && !run.ModTime.Before(startedAt.Add(-2*time.Second)) {
				if run.ErrorGifPath != "" {
					outcome.Status = TestStatusFailed
					outcome.StatusSource = TestSourceRunsGif
					outcome.Run = run
					outcome.DurationSec = time.Since(startedAt).Seconds()
					outcome.Hint = reporterHint
					return true
				}
				if !tc.HasReporter {
					if seenNewRunID != run.RunID {
						seenNewRunID = run.RunID
						seenNewRunAt = time.Now()
					}
					if run.ModTime.After(run.StartedAt.Add(2*time.Second)) || time.Since(seenNewRunAt) >= settle {
						// One final check for a late JSON result before inferring pass.
						if res, err := workspace.LoadTestResult(resultsDir, tc.TestName, tc.TestID); err == nil && res != nil {
							if res.FileModTime.After(beforeResultMod) && !res.FileModTime.Before(startedAt.Add(-1*time.Second)) {
								outcome.Status = res.Status
								outcome.StatusSource = TestSourceResultJSON
								outcome.Result = res
								outcome.Run = run
								outcome.DurationSec = time.Since(startedAt).Seconds()
								return true
							}
						}
						outcome.Status = TestStatusPassedInferred
						outcome.StatusSource = TestSourceRunsHeur
						outcome.Run = run
						outcome.DurationSec = time.Since(startedAt).Seconds()
						outcome.Hint = reporterHint
						return true
					}
				}
			}
		}
		return false
	}

	for {
		if checkOnce() {
			return outcome
		}
		if time.Now().After(deadline) {
			outcome.Status = TestStatusTimeout
			outcome.DurationSec = time.Since(startedAt).Seconds()
			outcome.Error = fmt.Sprintf("timed out after %s waiting for test result", timeout)
			return outcome
		}
		select {
		case <-ctx.Done():
			outcome.Status = TestStatusTimeout
			outcome.DurationSec = time.Since(startedAt).Seconds()
			outcome.Error = ctx.Err().Error()
			return outcome
		case <-ticker.C:
		}
	}
}

// ScaffoldTest generates a paste-ready PAD Test Case Robin script with the padc local JSON
// result reporter wrapping External.RunTestSubflow and validates it against the Action KB.
func (s *Service) ScaffoldTest(req TestScaffoldRequest) (TestScaffoldResult, error) {
	if strings.TrimSpace(req.Flow) == "" {
		return TestScaffoldResult{}, fmt.Errorf("flow is required")
	}
	if strings.TrimSpace(req.Subflow) == "" {
		return TestScaffoldResult{}, fmt.Errorf("subflow is required")
	}

	flowName, flowID, subflowName, inParams, outParams, err := s.resolveSubflowContract(req.Flow, req.Subflow, req.OutDir)
	if err != nil {
		return TestScaffoldResult{}, err
	}

	testName := strings.TrimSpace(req.TestName)
	if testName == "" {
		testName = "TC_" + exporter.SanitizeFileName(subflowName, "Subflow")
	}

	resultsDir := s.effectiveTestResultsDir(req.ResultsDir)
	if resultsDir == "" {
		resultsDir = filepath.Join(".", ".padc", "test-results")
	}
	sanitizedTest := workspace.SanitizeTestResultFileName(testName)
	resultPath := filepath.Join(resultsDir, sanitizedTest+".json")
	parentDir := filepath.Dir(resultsDir)
	folderName := filepath.Base(resultsDir)

	code := buildTestScaffoldRobin(testName, flowName, flowID, subflowName, parentDir, folderName, sanitizedTest, inParams, outParams)

	idx, err := s.loadKB()
	if err != nil {
		return TestScaffoldResult{}, err
	}
	checkRes := robin.CheckUnit(code, idx, robin.CheckOptions{
		File:                 sanitizedTest + ".robin",
		Unit:                 testName,
		AllowCloudConnectors: true,
	})

	copied := false
	if req.Clip {
		if err := s.opts.Clipboard.WriteText(code); err != nil {
			return TestScaffoldResult{}, fmt.Errorf("copy test scaffold to clipboard: %w", err)
		}
		copied = true
	}

	return TestScaffoldResult{
		TestName:     testName,
		FlowName:     flowName,
		FlowID:       flowID,
		SubflowName:  subflowName,
		ResultsDir:   resultsDir,
		ResultPath:   resultPath,
		Robin:        code,
		Copied:       copied,
		InputParams:  inParams,
		OutputParams: outParams,
		CheckErrors:  checkRes.ErrorCount,
		Diagnostics:  checkRes.Diagnostics,
	}, nil
}

func (s *Service) resolveSubflowContract(flowQuery, subflowQuery, outDirOverride string) (flowName, flowID, subflowName string, inParams, outParams []string, err error) {
	outDir := s.effectiveFlowsDir(outDirOverride)

	// 1. Prefer exported flow directory metadata if present.
	if dirs, derr := resolveExportedFlowDirs(outDir, flowQuery); derr == nil && len(dirs) > 0 {
		fd := dirs[0]
		if meta, merr := readFlowMetaFile(fd); merr == nil {
			var avail []string
			for _, sf := range meta.Subflows {
				avail = append(avail, sf.Name)
				if strings.EqualFold(sf.Name, subflowQuery) ||
					strings.EqualFold(exporter.SanitizeFileName(sf.Name, sf.Name), subflowQuery) {
					return meta.FlowName, meta.FlowID, sf.Name, sf.InputParams, sf.OutputParams, nil
				}
			}
			return "", "", "", nil, nil, fmt.Errorf("subflow %q not found in flow %q (available: %s)", subflowQuery, meta.FlowName, strings.Join(avail, ", "))
		}
	}

	// 2. Fallback to live PAD snapshots.
	snaps, serr := s.discoverFiltered(outDir, flowQuery)
	if serr != nil {
		return "", "", "", nil, nil, serr
	}
	for _, snap := range snaps {
		if snap.Kind == workspace.KindTestCase {
			continue
		}
		parsed := robin.Parse(snap.Script)
		var avail []string
		for _, sf := range parsed.Subflows {
			avail = append(avail, sf.Name)
			if strings.EqualFold(sf.Name, subflowQuery) {
				return snap.FlowName, snap.FlowID, sf.Name, sf.InputParams, sf.OutputParams, nil
			}
		}
		return "", "", "", nil, nil, fmt.Errorf("subflow %q not found in flow %q (available: %s)", subflowQuery, snap.FlowName, strings.Join(avail, ", "))
	}

	return "", "", "", nil, nil, fmt.Errorf("flow %q not found in %q or local PAD directories", flowQuery, outDir)
}

func buildTestScaffoldRobin(
	testName, flowName, flowID, subflowName, parentDir, folderName, sanitizedTestName string,
	inParams, outParams []string,
) string {
	escTriple := func(s string) string {
		s = strings.ReplaceAll(s, "\\", "\\\\")
		s = strings.ReplaceAll(s, "'", "\\'")
		s = strings.ReplaceAll(s, "%", "%%")
		return s
	}
	escSingle := func(s string) string {
		return strings.ReplaceAll(s, "'", "\\'")
	}

	var callArgs strings.Builder
	fmt.Fprintf(&callArgs, "External.RunTestSubflow FlowId: '%s' SubFlowName: '%s' ResultScope=> ResultScope",
		escSingle(flowID), escSingle(subflowName))
	for _, p := range inParams {
		fmt.Fprintf(&callArgs, " @%s: $''''''", p)
	}
	for _, p := range outParams {
		fmt.Fprintf(&callArgs, " @%s=> %s", p, p)
	}

	var assertLine string
	if len(outParams) > 0 {
		firstOut := outParams[0]
		assertLine = fmt.Sprintf("Testing.Assert ValueToAssert: IsNotEmpty(%s) ErrorMessage: $'''Caso 1: %s no debia venir vacio (obtenido: %%%s%%)'''",
			firstOut, firstOut, firstOut)
	} else {
		assertLine = "Testing.Assert ValueToAssert: True ErrorMessage: $'''Caso 1: reemplaza esta expresion por tu asercion real'''"
	}

	var b strings.Builder
	b.WriteString("**REGION padc_test_harness_init\n")
	fmt.Fprintf(&b, "SET TestName TO $'''%s'''\n", escTriple(testName))
	fmt.Fprintf(&b, "SET TargetFlowId TO $'''%s'''\n", escTriple(flowID))
	fmt.Fprintf(&b, "SET PadcHomeDir TO $'''%s'''\n", escTriple(parentDir))
	fmt.Fprintf(&b, "SET ResultsFolderName TO $'''%s'''\n", escTriple(folderName))
	b.WriteString("SET ResultsDir TO $'''%PadcHomeDir%\\\\%ResultsFolderName%'''\n")
	fmt.Fprintf(&b, "SET TestResultPath TO $'''%%ResultsDir%%\\\\%s.json'''\n", escTriple(sanitizedTestName))
	b.WriteString("SET CurrentCase TO $''''''\n")
	b.WriteString("SET FailedCase TO $''''''\n")
	b.WriteString("SET FailedMsg TO $''''''\n")
	b.WriteString("SET TestFailed TO False\n")
	b.WriteString("SET CasesTotal TO 1\n")
	b.WriteString("SET CasesPassed TO 0\n")
	b.WriteString("**ENDREGION\n\n")

	b.WriteString("BLOCK\n")
	b.WriteString("ON BLOCK ERROR\n")
	b.WriteString("    SET TestFailed TO True\n")
	b.WriteString("END\n")
	b.WriteString("    **REGION case_1\n")
	b.WriteString("    SET CurrentCase TO $'''case_1'''\n")
	fmt.Fprintf(&b, "    @@flowname: '%s'\n", escSingle(flowName))
	fmt.Fprintf(&b, "    @@subflowname: '%s'\n", escSingle(subflowName))
	b.WriteString("    " + callArgs.String() + "\n")
	b.WriteString("    " + assertLine + "\n")
	b.WriteString("    SET CasesPassed TO CasesPassed + 1\n")
	b.WriteString("    **ENDREGION\n")
	b.WriteString("END\n\n")

	b.WriteString("IF TestFailed = True THEN\n")
	b.WriteString("    ERROR => LastErr Reset: True\n")
	b.WriteString("    SET FailedCase TO CurrentCase\n")
	b.WriteString("    SET FailedMsg TO $'''%LastErr%'''\n")
	b.WriteString("END\n\n")

	b.WriteString("**REGION padc_write_test_result\n")
	b.WriteString("DateTime.GetCurrentDateTime.Local DateTimeFormat: DateTime.DateTimeFormat.DateAndTime CurrentDateTime=> NowDt\n")
	b.WriteString("Text.ConvertDateTimeToText.FromCustomDateTime DateTime: NowDt CustomFormat: $'''yyyy-MM-ddTHH:mm:ss''' Result=> FinishedAt\n")
	b.WriteString("SET PassedFlag TO True\n")
	b.WriteString("SET StatusStr TO $'''passed'''\n")
	b.WriteString("IF TestFailed = True THEN\n")
	b.WriteString("    SET PassedFlag TO False\n")
	b.WriteString("    SET StatusStr TO $'''failed'''\n")
	b.WriteString("END\n")
	b.WriteString("SET ResultObj TO { 'schema_version': 1, 'test_name': TestName, 'target_flow_id': TargetFlowId, 'status': StatusStr, 'passed': PassedFlag, 'cases_total': CasesTotal, 'cases_passed': CasesPassed, 'failed_case': FailedCase, 'error_message': FailedMsg, 'finished_at': FinishedAt }\n")
	b.WriteString("Variables.ConvertCustomObjectToJson CustomObject: ResultObj Json=> ResultJson\n")
	b.WriteString("IF (Folder.IfFolderExists.DoesNotExist Path: ResultsDir) THEN\n")
	b.WriteString("    Folder.Create FolderPath: PadcHomeDir FolderName: ResultsFolderName Folder=> CreatedResultsDir\n")
	b.WriteString("END\n")
	b.WriteString("File.WriteText File: TestResultPath TextToWrite: ResultJson AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n")
	b.WriteString("**ENDREGION\n\n")

	b.WriteString("IF TestFailed = True THEN\n")
	b.WriteString("    Testing.Assert ValueToAssert: False ErrorMessage: $'''[%FailedCase%] %FailedMsg%'''\n")
	b.WriteString("END\n")

	return b.String()
}
