package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Khaym03/padc/internal/robin"
)

// KindFlow and KindTestCase identify discovered PAD items.
const (
	KindFlow     = "flow"
	KindTestCase = "test_case"
)

var reUUIDLike = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type manifestModuleRef struct {
	AssemblyName string `json:"AssemblyName"`
	Name         string `json:"Name"`
}

func manifestReferencesTesting(m *FlowManifest) bool {
	if m == nil || len(m.ModuleReferences) == 0 {
		return false
	}
	var refs []manifestModuleRef
	if err := json.Unmarshal(m.ModuleReferences, &refs); err != nil {
		return false
	}
	for _, r := range refs {
		if strings.EqualFold(r.Name, "Testing") ||
			strings.EqualFold(r.AssemblyName, "Microsoft.Flow.RPA.Desktop.Modules.Testing.Actions") {
			return true
		}
	}
	return false
}

func classifySnapshot(snap *FlowSnapshot) {
	calls := robin.ExtractTestSubflowCalls(snap.Script)
	if len(calls) == 0 && !manifestReferencesTesting(snap.Manifest) {
		snap.Kind = KindFlow
		return
	}

	snap.Kind = KindTestCase
	subSeen := make(map[string]struct{})
	for _, c := range calls {
		if snap.TargetFlowID == "" && strings.TrimSpace(c.FlowID) != "" {
			snap.TargetFlowID = strings.TrimSpace(c.FlowID)
		}
		if snap.TargetFlowName == "" && strings.TrimSpace(c.FlowName) != "" {
			snap.TargetFlowName = strings.TrimSpace(c.FlowName)
		}
		if sf := strings.TrimSpace(c.SubFlowName); sf != "" {
			key := strings.ToLower(sf)
			if _, ok := subSeen[key]; !ok {
				subSeen[key] = struct{}{}
				snap.TargetSubflows = append(snap.TargetSubflows, sf)
			}
		}
	}
	slices.SortFunc(snap.TargetSubflows, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})

	if snap.TargetFlowID == "" && snap.WorkspaceDir != "" {
		if entries, err := os.ReadDir(snap.WorkspaceDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() || !reUUIDLike.MatchString(e.Name()) {
					continue
				}
				sub := filepath.Join(snap.WorkspaceDir, e.Name())
				_, hasRobin := os.Stat(filepath.Join(sub, "script.robin"))
				_, hasPData := os.Stat(filepath.Join(sub, "pData"))
				if hasRobin == nil || hasPData == nil {
					snap.TargetFlowID = e.Name()
					break
				}
			}
		}
	}
}

// LocalRunInfo describes the newest local PAD run directory under Console\Scripts\<FlowGUID>\Runs\<RunGUID>.
type LocalRunInfo struct {
	RunID        string    `json:"run_id"`
	Dir          string    `json:"dir"`
	ModTime      time.Time `json:"mod_time"`
	StartedAt    time.Time `json:"started_at"`
	ErrorGifPath string    `json:"error_gif_path,omitempty"`
}

// LatestLocalRun inspects <scriptsDir>/<flowID>/Runs and returns metadata for the most recent run directory.
// Returns (nil, nil) when no runs exist.
func LatestLocalRun(scriptsDir, flowID string) (*LocalRunInfo, error) {
	if strings.TrimSpace(scriptsDir) == "" || strings.TrimSpace(flowID) == "" {
		return nil, nil
	}
	runsDir := filepath.Join(scriptsDir, flowID, "Runs")
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var best *LocalRunInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		runDir := filepath.Join(runsDir, e.Name())
		runStat, err := e.Info()
		if err != nil {
			continue
		}
		info := &LocalRunInfo{
			RunID:     e.Name(),
			Dir:       runDir,
			ModTime:   runStat.ModTime(),
			StartedAt: runStat.ModTime(),
		}

		binDir := filepath.Join(runDir, "Binaries")
		if binStat, err := os.Stat(binDir); err == nil && binStat.IsDir() {
			info.StartedAt = binStat.ModTime()
			var newestGifTime time.Time
			if binEntries, err := os.ReadDir(binDir); err == nil {
				for _, be := range binEntries {
					if be.IsDir() {
						continue
					}
					bStat, err := be.Info()
					if err != nil {
						continue
					}
					if bStat.ModTime().After(info.ModTime) {
						info.ModTime = bStat.ModTime()
					}
					if strings.EqualFold(filepath.Ext(be.Name()), ".gif") {
						if info.ErrorGifPath == "" || bStat.ModTime().After(newestGifTime) {
							newestGifTime = bStat.ModTime()
							info.ErrorGifPath = filepath.Join(binDir, be.Name())
						}
					}
				}
			}
		}

		if best == nil || info.ModTime.After(best.ModTime) {
			best = info
		}
	}
	return best, nil
}

// TestResultFile represents a structured local result written by a padc-instrumented PAD test case.
type TestResultFile struct {
	SchemaVersion int       `json:"schema_version,omitempty"`
	TestName      string    `json:"test_name"`
	TestID        string    `json:"test_id,omitempty"`
	TargetFlowID  string    `json:"target_flow_id,omitempty"`
	Status        string    `json:"status"`
	Passed        bool      `json:"passed"`
	CasesTotal    int       `json:"cases_total,omitempty"`
	CasesPassed   int       `json:"cases_passed,omitempty"`
	FailedCase    string    `json:"failed_case,omitempty"`
	ErrorMessage  string    `json:"error_message,omitempty"`
	DurationSec   float64   `json:"duration_sec,omitempty"`
	FinishedAt    string    `json:"finished_at,omitempty"`
	FilePath      string    `json:"file_path,omitempty"`
	FileModTime   time.Time `json:"-"`
}

// SanitizeTestResultFileName replaces characters invalid in Windows filenames with underscores.
func SanitizeTestResultFileName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if unicode.IsControl(r) {
				b.WriteByte('_')
			} else {
				b.WriteRune(r)
			}
		}
	}
	res := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if res == "" {
		return "test"
	}
	return res
}

// LoadTestResult reads the freshest matching result JSON from resultsDir by sanitized testName or testID.
// Returns (nil, nil) when no matching file exists.
func LoadTestResult(resultsDir, testName, testID string) (*TestResultFile, error) {
	if strings.TrimSpace(resultsDir) == "" {
		return nil, nil
	}

	var candidates []string
	if strings.TrimSpace(testName) != "" {
		candidates = append(candidates, filepath.Join(resultsDir, SanitizeTestResultFileName(testName)+".json"))
	}
	if strings.TrimSpace(testID) != "" {
		p := filepath.Join(resultsDir, SanitizeTestResultFileName(testID)+".json")
		if !slices.Contains(candidates, p) {
			candidates = append(candidates, p)
		}
	}

	var bestPath string
	var bestMod time.Time
	for _, p := range candidates {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if bestPath == "" || st.ModTime().After(bestMod) {
			bestPath = p
			bestMod = st.ModTime()
		}
	}
	if bestPath == "" {
		return nil, nil
	}

	raw, err := os.ReadFile(bestPath)
	if err != nil {
		return nil, err
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\uFEFF"))

	var rf TestResultFile
	if err := json.Unmarshal(raw, &rf); err != nil {
		return nil, err
	}
	rf.Status = strings.ToLower(strings.TrimSpace(rf.Status))
	if rf.Status != "" {
		rf.Passed = rf.Status == "passed"
	} else if rf.Passed {
		rf.Status = "passed"
	} else {
		rf.Status = "failed"
	}
	rf.FilePath = bestPath
	rf.FileModTime = bestMod
	return &rf, nil
}
