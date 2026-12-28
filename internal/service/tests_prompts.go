package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

// TestFailurePromptRequest configures building a browser-AI prompt for a failing PAD test case.
type TestFailurePromptRequest struct {
	Flow       string
	TestID     string
	OutDir     string
	ResultsDir string
	ScriptsDir string
	Clip       bool
}

// TestWritePromptRequest configures building a browser-AI prompt to write PAD tests for a subflow.
type TestWritePromptRequest struct {
	Flow       string
	Subflow    string
	TestName   string
	OutDir     string
	ResultsDir string
	Clip       bool
}

// TestPromptResult holds a generated prompt ready to paste into a browser-based AI.
type TestPromptResult struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Copied bool   `json:"copied"`
	Bytes  int    `json:"bytes"`
}

// TestValidationResult reports validation of a PAD test case Robin script (or AI Markdown response).
type TestValidationResult struct {
	Code         string                  `json:"code"`
	Valid        bool                    `json:"valid"`
	ErrorCount   int                     `json:"error_count"`
	WarningCount int                     `json:"warning_count"`
	HasReporter  bool                    `json:"has_reporter"`
	Copied       bool                    `json:"copied"`
	Calls        []robin.TestSubflowCall `json:"calls,omitempty"`
	Diagnostics  []robin.Diagnostic      `json:"diagnostics,omitempty"`
}

func formatTestsMarkdown(tests []TestCaseInfo) string {
	var b strings.Builder
	b.WriteString("Preserve existing subflow names and `IN`/`OUT` parameter contracts unless asked, because these PAD test cases invoke them directly.\n\n")
	b.WriteString("| Test Case | Target Subflows | Status | Reporter | Last Failure |\n")
	b.WriteString("| :--- | :--- | :--- | :--- | :--- |\n")
	for _, tc := range tests {
		subs := "-"
		if len(tc.TargetSubflows) > 0 {
			subs = "`" + strings.Join(tc.TargetSubflows, "`, `") + "`"
		}
		if len(tc.MissingSubflows) > 0 {
			subs += " (missing: `" + strings.Join(tc.MissingSubflows, "`, `") + "`)"
		}
		rep := "heuristic"
		if tc.HasReporter {
			rep = "JSON"
		}
		fail := "-"
		if tc.LatestResult != nil && (tc.LatestResult.FailedCase != "" || tc.LatestResult.ErrorMessage != "") {
			parts := make([]string, 0, 2)
			if tc.LatestResult.FailedCase != "" {
				parts = append(parts, "`"+tc.LatestResult.FailedCase+"`")
			}
			if tc.LatestResult.ErrorMessage != "" {
				msg := strings.ReplaceAll(tc.LatestResult.ErrorMessage, "|", `\|`)
				msg = strings.ReplaceAll(msg, "\n", " ")
				parts = append(parts, msg)
			}
			fail = strings.Join(parts, ": ")
		} else if tc.Status == TestStatusFailed && tc.LatestRun != nil && tc.LatestRun.ErrorGifPath != "" {
			fail = "error GIF captured (no JSON reporter)"
		}
		fmt.Fprintf(&b, "| `%s` | %s | `%s` | %s | %s |\n", tc.TestName, subs, tc.Status, rep, fail)
	}
	return b.String()
}

// BuildFailurePrompt creates a self-contained Markdown prompt describing a failing PAD test case,
// its target subflow source code, and the output format expected by ApplyAIResponse.
func (s *Service) BuildFailurePrompt(req TestFailurePromptRequest) (TestPromptResult, error) {
	outDir := s.effectiveFlowsDir(req.OutDir)
	listRep, err := s.ListTests(TestListRequest{
		Filter:     req.Flow,
		OutDir:     outDir,
		ResultsDir: req.ResultsDir,
		ScriptsDir: req.ScriptsDir,
	})
	if err != nil {
		return TestPromptResult{}, err
	}
	if len(listRep.Tests) == 0 && strings.TrimSpace(req.TestID) != "" {
		listRep, err = s.ListTests(TestListRequest{
			OutDir:     outDir,
			ResultsDir: req.ResultsDir,
			ScriptsDir: req.ScriptsDir,
		})
		if err != nil {
			return TestPromptResult{}, err
		}
	}

	var tc *TestCaseInfo
	if q := strings.TrimSpace(req.TestID); q != "" {
		for i := range listRep.Tests {
			if strings.EqualFold(listRep.Tests[i].TestID, q) || strings.EqualFold(listRep.Tests[i].TestName, q) {
				tc = &listRep.Tests[i]
				break
			}
		}
	} else {
		for i := range listRep.Tests {
			if listRep.Tests[i].Status == TestStatusFailed {
				tc = &listRep.Tests[i]
				break
			}
		}
		if tc == nil && len(listRep.Tests) > 0 {
			tc = &listRep.Tests[0]
		}
	}
	if tc == nil {
		return TestPromptResult{}, fmt.Errorf("no matching PAD test case found for flow %q", req.Flow)
	}

	// Read live Test Case script.
	tcScript := ""
	if snaps, err := s.discoverFiltered(outDir, tc.TestID); err == nil {
		for _, snap := range snaps {
			if strings.EqualFold(snap.FlowID, tc.TestID) {
				tcScript = snap.Script
				break
			}
		}
	}

	// Resolve target flow exported directory to attach target subflows + flow.io.json.
	type codeBlock struct {
		path string
		lang string
		body string
	}
	var flowBlocks []codeBlock
	flowDirQuery := tc.TargetFlowID
	if flowDirQuery == "" {
		flowDirQuery = req.Flow
	}
	if flowDirQuery == "" {
		flowDirQuery = tc.TargetFlowName
	}
	if dirs, derr := resolveExportedFlowDirs(outDir, flowDirQuery); derr == nil && len(dirs) > 0 {
		fd := dirs[0]
		if raw, err := os.ReadFile(filepath.Join(fd, "flow.io.json")); err == nil && len(raw) > 0 {
			flowBlocks = append(flowBlocks, codeBlock{path: "flow.io.json", lang: "json", body: string(raw)})
		}
		units := listExportedUnits(fd)
		for _, sfName := range tc.TargetSubflows {
			san := exporter.SanitizeFileName(sfName, sfName)
			for _, u := range units {
				if strings.EqualFold(u.Name, sfName) || strings.EqualFold(u.Name, san) {
					if raw, err := os.ReadFile(u.Path); err == nil {
						flowBlocks = append(flowBlocks, codeBlock{path: filepath.ToSlash(u.RelPath), lang: "robin", body: string(raw)})
					}
					break
				}
			}
		}
	}

	flowLabel := tc.TargetFlowName
	if flowLabel == "" {
		flowLabel = req.Flow
	}
	if flowLabel == "" {
		flowLabel = tc.TargetFlowID
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# PAD Test Failure — %s\n\n", tc.TestName)
	fmt.Fprintf(&b, "- **Flow:** `%s`\n", flowLabel)
	if tc.TargetFlowID != "" {
		fmt.Fprintf(&b, "- **Target Flow ID:** `%s`\n", tc.TargetFlowID)
	}
	fmt.Fprintf(&b, "- **Test Case:** `%s` (`%s`)\n", tc.TestName, tc.TestID)
	fmt.Fprintf(&b, "- **Status:** `%s` (source: `%s`)\n", tc.Status, tc.StatusSource)
	if len(tc.TargetSubflows) > 0 {
		fmt.Fprintf(&b, "- **Target Subflows:** `%s`\n", strings.Join(tc.TargetSubflows, "`, `"))
	}
	if len(tc.MissingSubflows) > 0 {
		fmt.Fprintf(&b, "- **Missing Subflows:** `%s`\n", strings.Join(tc.MissingSubflows, "`, `"))
	}
	b.WriteByte('\n')

	if tc.LatestResult != nil && (tc.LatestResult.FailedCase != "" || tc.LatestResult.ErrorMessage != "") {
		b.WriteString("## Failure Details\n\n")
		if tc.LatestResult.FailedCase != "" {
			fmt.Fprintf(&b, "- **Failed case:** `%s`\n", tc.LatestResult.FailedCase)
		}
		if tc.LatestResult.ErrorMessage != "" {
			fmt.Fprintf(&b, "- **Error message:** %s\n", tc.LatestResult.ErrorMessage)
		}
		b.WriteByte('\n')
	} else if tc.LatestRun != nil && tc.LatestRun.ErrorGifPath != "" {
		b.WriteString("## Failure Details\n\n")
		fmt.Fprintf(&b, "- No local JSON reporter is installed in this test case yet, so only the PAD error GIF was captured at:\n  `%s`\n", tc.LatestRun.ErrorGifPath)
		b.WriteString("- If you can attach that GIF to this chat, include it; otherwise inspect the subflow and test case below.\n\n")
	}

	if len(flowBlocks) > 0 {
		b.WriteString("## Flow Files Under Test\n\n")
		for _, fb := range flowBlocks {
			fmt.Fprintf(&b, "```%s file=\"%s\"\n%s", fb.lang, fb.path, fb.body)
			if fb.body != "" && !strings.HasSuffix(fb.body, "\n") {
				b.WriteByte('\n')
			}
			b.WriteString("```\n\n")
		}
	}

	if strings.TrimSpace(tcScript) != "" {
		b.WriteString("## Current Test Case Script\n\n")
		fmt.Fprintf(&b, "```robin\n%s", tcScript)
		if !strings.HasSuffix(tcScript, "\n") {
			b.WriteByte('\n')
		}
		b.WriteString("```\n\n")
	}

	b.WriteString("## Task & Output Format\n\n")
	b.WriteString("Diagnose why this test failed and provide the minimal fix.\n\n")
	b.WriteString("- If you modify any **flow** file, return its FULL updated content inside a fenced block with `file=\"<relative-path>\"` (for example ```` ```robin file=\"subflows/Example.robin\" ````) so the user can import it straight into **padc desktop**.\n")
	b.WriteString("- If the **test case** itself should change instead (or also), return the complete updated test case separately in a plain ```` ```robin ```` block (without `file=...`) so the user can validate it with **Validate AI test** and paste it into PAD.\n")
	b.WriteString("- Remember: `External.RunTestSubflow` flattens `CustomObject` `@Output=>` values to `.ToString()` text (`{ 'Key': Value, ... }`); assert them with `Contains(...)` instead of `Obj['Key']`.\n")

	prompt := b.String()
	copied := false
	if req.Clip {
		if err := s.opts.Clipboard.WriteText(prompt); err != nil {
			return TestPromptResult{}, fmt.Errorf("copy failure prompt to clipboard: %w", err)
		}
		copied = true
	}
	return TestPromptResult{
		Title:  tc.TestName,
		Prompt: prompt,
		Copied: copied,
		Bytes:  len(prompt),
	}, nil
}

// BuildWriteTestPrompt creates a browser-AI prompt asking an LLM to author 4–6 Classic Robin
// test cases wrapped in the padc local JSON reporter harness for a given subflow.
func (s *Service) BuildWriteTestPrompt(req TestWritePromptRequest) (TestPromptResult, error) {
	scaf, err := s.ScaffoldTest(TestScaffoldRequest{
		Flow:       req.Flow,
		Subflow:    req.Subflow,
		TestName:   req.TestName,
		OutDir:     req.OutDir,
		ResultsDir: req.ResultsDir,
		Clip:       false,
	})
	if err != nil {
		return TestPromptResult{}, err
	}

	subCode := s.readSubflowSource(req.OutDir, scaf.FlowID, scaf.FlowName, scaf.SubflowName)

	var b strings.Builder
	fmt.Fprintf(&b, "# Write PAD Test Cases — %s\n\n", scaf.SubflowName)
	fmt.Fprintf(&b, "- **Flow:** `%s` (`%s`)\n", scaf.FlowName, scaf.FlowID)
	fmt.Fprintf(&b, "- **Subflow:** `%s`\n", scaf.SubflowName)
	fmt.Fprintf(&b, "- **Test Case Name:** `%s`\n", scaf.TestName)
	if len(scaf.InputParams) > 0 {
		fmt.Fprintf(&b, "- **Inputs:** `%s`\n", strings.Join(scaf.InputParams, "`, `"))
	}
	if len(scaf.OutputParams) > 0 {
		fmt.Fprintf(&b, "- **Outputs:** `%s`\n", strings.Join(scaf.OutputParams, "`, `"))
	}
	b.WriteByte('\n')

	if strings.TrimSpace(subCode) != "" {
		b.WriteString("## Subflow Source Code\n\n")
		fmt.Fprintf(&b, "```robin\n%s", subCode)
		if !strings.HasSuffix(subCode, "\n") {
			b.WriteByte('\n')
		}
		b.WriteString("```\n\n")
	}

	b.WriteString("## Exact `padc` Test Harness Scaffold\n\n")
	b.WriteString("Keep the `padc_test_harness_init` region, the `BLOCK` / `ON BLOCK ERROR` wrapper, the `padc_write_test_result` region, and the final `IF TestFailed = True THEN Testing.Assert ... END` intact. Replace `case_1` with 4–6 thorough test cases (happy path + edge/error cases), set `CurrentCase` before each case, increment `CasesPassed` at the end of each case, and update `CasesTotal` to match.\n\n")
	fmt.Fprintf(&b, "```robin\n%s", scaf.Robin)
	if !strings.HasSuffix(scaf.Robin, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("```\n\n")

	b.WriteString("## Hard PAD Classic Robin Testing Rules\n\n")
	b.WriteString("1. **CustomObject outputs are flattened to text:** `External.RunTestSubflow` returns `@Output=>` `CustomObject` values as `.ToString()` text (e.g. `{ 'Key': Value, ... }`, NOT valid JSON and NOT indexable). Assert fields using `Contains(OutVar, $'''\\'Key\\': Value,''', False)` instead of `OutVar['Key']`.\n")
	b.WriteString("2. **Escape rules inside `$'''...'''`:** Escape literal single quotes as `\\'`, literal percent signs as `%%`, and literal double quotes in JSON inputs as `\\\"`. Double backslashes in paths (`C:\\\\Temp`). Never write `%var%` outside `$'''...'''`.\n")
	b.WriteString("3. **No `ON ERROR` on `SET` / `IF` / `LOOP` / `CALL`:** Keep everything inside the single outer `BLOCK` / `ON BLOCK ERROR`.\n")
	b.WriteString("4. **No `FUNCTION` / `END FUNCTION` wrappers:** Output only the body to paste into PAD Test Case Designer's `Main` tab.\n")
	b.WriteString("5. **Output format:** Return **one** complete ```` ```robin ```` code block ready to paste into **padc desktop -> Validate AI test**.\n")

	prompt := b.String()
	copied := false
	if req.Clip {
		if err := s.opts.Clipboard.WriteText(prompt); err != nil {
			return TestPromptResult{}, fmt.Errorf("copy write-test prompt to clipboard: %w", err)
		}
		copied = true
	}
	return TestPromptResult{
		Title:  scaf.TestName,
		Prompt: prompt,
		Copied: copied,
		Bytes:  len(prompt),
	}, nil
}

func (s *Service) readSubflowSource(outDirOverride, flowID, flowName, subflowName string) string {
	outDir := s.effectiveFlowsDir(outDirOverride)
	query := flowID
	if query == "" {
		query = flowName
	}
	if dirs, err := resolveExportedFlowDirs(outDir, query); err == nil && len(dirs) > 0 {
		san := exporter.SanitizeFileName(subflowName, subflowName)
		for _, u := range listExportedUnits(dirs[0]) {
			if strings.EqualFold(u.Name, subflowName) || strings.EqualFold(u.Name, san) {
				if raw, err := os.ReadFile(u.Path); err == nil {
					return string(raw)
				}
			}
		}
	}
	if snaps, err := s.discoverFiltered(outDir, query); err == nil {
		for _, snap := range snaps {
			if snap.Kind == workspace.KindTestCase {
				continue
			}
			parsed := robin.Parse(snap.Script)
			for _, sf := range parsed.Subflows {
				if strings.EqualFold(sf.Name, subflowName) {
					return sf.Body
				}
			}
		}
	}
	return ""
}

// ValidateTestCode extracts a Classic Robin test case script from raw text or a Markdown
// fenced code block, validates it with the Action KB, and optionally copies clean Robin.
func (s *Service) ValidateTestCode(text string, copyClean bool) (TestValidationResult, error) {
	code := extractRobinFromText(text)
	if strings.TrimSpace(code) == "" {
		return TestValidationResult{}, fmt.Errorf("no Robin test code found in input")
	}

	idx, err := s.loadKB()
	if err != nil {
		return TestValidationResult{}, err
	}

	res := robin.CheckUnit(code, idx, robin.CheckOptions{
		File:                 "TestCase.robin",
		Unit:                 "TestCase",
		AllowCloudConnectors: true,
	})
	warnCount := 0
	for _, d := range res.Diagnostics {
		if d.Severity == robin.SeverityWarning {
			warnCount++
		}
	}

	copied := false
	if copyClean && res.ErrorCount == 0 {
		if err := s.opts.Clipboard.WriteText(code); err != nil {
			return TestValidationResult{}, fmt.Errorf("copy validated test code to clipboard: %w", err)
		}
		copied = true
	}

	return TestValidationResult{
		Code:         code,
		Valid:        res.ErrorCount == 0,
		ErrorCount:   res.ErrorCount,
		WarningCount: warnCount,
		HasReporter:  scriptHasTestReporter(code),
		Copied:       copied,
		Calls:        robin.ExtractTestSubflowCalls(code),
		Diagnostics:  res.Diagnostics,
	}, nil
}

// extractRobinFromText returns the body of the first fenced code block (preferring robin)
// when present, otherwise returns the trimmed raw input.
func extractRobinFromText(text string) string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")

	type block struct {
		lang string
		body string
	}
	var blocks []block
	inFence := false
	fenceLen := 0
	curLang := ""
	var buf []string

	for _, line := range lines {
		st := strings.TrimSpace(line)
		if !inFence {
			if strings.HasPrefix(st, "```") {
				n := 0
				for n < len(st) && st[n] == '`' {
					n++
				}
				info := strings.ToLower(strings.TrimSpace(st[n:]))
				// Skip flow file blocks (e.g. file="subflows/...") when a plain robin test block exists.
				lang := info
				if sp := strings.IndexAny(lang, " \t"); sp >= 0 {
					lang = lang[:sp]
				}
				if strings.Contains(info, "file=") {
					lang = "file:" + lang
				}
				inFence = true
				fenceLen = n
				curLang = lang
				buf = buf[:0]
			}
			continue
		}
		if strings.HasPrefix(st, strings.Repeat("`", fenceLen)) && strings.TrimSpace(strings.TrimLeft(st, "`")) == "" {
			blocks = append(blocks, block{lang: curLang, body: strings.Join(buf, "\n") + "\n"})
			inFence = false
			continue
		}
		buf = append(buf, line)
	}

	if len(blocks) == 0 {
		return trimmed
	}
	for _, b := range blocks {
		if b.lang == "robin" {
			return b.body
		}
	}
	for _, b := range blocks {
		if !strings.HasPrefix(b.lang, "file:") && (b.lang == "" || b.lang == "text" || b.lang == "pad") {
			return b.body
		}
	}
	return blocks[0].body
}
