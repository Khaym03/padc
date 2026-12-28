package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/watcher"
	"github.com/Khaym03/padc/internal/workspace"
)

// UnitState describes the synchronization state of an exported Robin unit.
type UnitState string

const (
	StateSynced   UnitState = "SYNCED"
	StateModified UnitState = "MODIFIED"
	StateConflict UnitState = "CONFLICT"
	StateOutdated UnitState = "OUTDATED"
	StateNew      UnitState = "NEW"
)

// ListRequest filters flows discovered from local PAD directories.
type ListRequest struct {
	Flow   string
	OutDir string // Optional exported flows directory hint used for alias lookup
}

// FlowListItem describes a discovered local PAD flow.
type FlowListItem struct {
	FlowName       string   `json:"flow_name"`
	FlowID         string   `json:"flow_id"`
	Kind           string   `json:"kind,omitempty"`
	TargetFlowID   string   `json:"target_flow_id,omitempty"`
	TargetSubflows []string `json:"target_subflows,omitempty"`
	ETag           string   `json:"etag,omitempty"`
	Subflows       int      `json:"subflows"`
	Arguments      int      `json:"arguments"`
	Lines          int      `json:"lines"`
	ScriptSource   string   `json:"script_source"`
	ModTime        string   `json:"mod_time"`

	Stamp string `json:"-"` // Changes whenever PAD saves the flow, with finer resolution than ModTime.
}

// List discovers locally cached PAD flows across Console\Workspace and PADDebuggerTemp.
func (s *Service) List(req ListRequest) ([]FlowListItem, error) {
	outHint := s.effectiveFlowsDir(req.OutDir)
	snaps, err := s.discoverFiltered(outHint, req.Flow)
	if err != nil {
		return nil, err
	}

	items := make([]FlowListItem, 0, len(snaps))
	for _, snap := range snaps {
		parsed := robin.Parse(snap.Script)
		argCount := len(parsed.Arguments)
		if snap.PData != nil && len(snap.PData.Arguments) > 0 {
			argCount = len(snap.PData.Arguments)
		}
		item := FlowListItem{
			FlowName:       snap.FlowName,
			FlowID:         snap.FlowID,
			Kind:           snap.Kind,
			TargetFlowID:   snap.TargetFlowID,
			TargetSubflows: snap.TargetSubflows,
			Subflows:       len(parsed.Subflows),
			Arguments:      argCount,
			Lines:          countLines(parsed.Raw),
			ScriptSource:   snap.ScriptSource,
			ModTime:        snap.ModTime.UTC().Format(time.RFC3339),
			Stamp:          fmt.Sprintf("%d/%s", snap.ModTime.UnixNano(), snap.HashDir),
		}
		if snap.PData != nil {
			item.ETag = snap.PData.ETag
		}
		items = append(items, item)
	}
	return items, nil
}

// ExportRequest configures a flow export from local PAD directories.
type ExportRequest struct {
	Flow   string
	OutDir string
	Clean  bool
	Force  bool

	ForceUnits []string // Units whose local edits are replaced by PAD's version; needs a Flow.
}

// ExportReport aggregates the outcome of exporting one or more flows.
type ExportReport struct {
	OutDir         string                `json:"out_dir"`
	Flows          []exporter.FlowResult `json:"flows"`
	TotalWritten   int                   `json:"total_written"`
	TotalSkipped   int                   `json:"total_skipped"`
	TotalRemoved   int                   `json:"total_removed"`
	TotalConflicts int                   `json:"total_conflicts"`
}

// Export writes discovered PAD flows to disk while protecting locally edited .robin units unless Force is true.
func (s *Service) Export(req ExportRequest) (ExportReport, error) {
	outDir := s.effectiveFlowsDir(req.OutDir)
	snaps, err := s.discoverFiltered(outDir, req.Flow)
	if err != nil {
		return ExportReport{}, err
	}
	if len(snaps) == 0 {
		if strings.TrimSpace(req.Flow) != "" {
			return ExportReport{}, fmt.Errorf("no local PAD flows matched %q", req.Flow)
		}
		dirs, _ := s.searchDirs()
		return ExportReport{}, fmt.Errorf("no local PAD flows found in %s", strings.Join(dirs, ", "))
	}

	if len(req.ForceUnits) > 0 && len(snaps) != 1 {
		return ExportReport{}, fmt.Errorf("replacing single units needs exactly one flow, %q matched %d", req.Flow, len(snaps))
	}

	results, err := exporter.ExportAll(snaps, exporter.Options{
		OutDir:     outDir,
		Clean:      req.Clean,
		Force:      req.Force,
		ForceUnits: req.ForceUnits,
	})
	if err != nil {
		return ExportReport{}, err
	}

	report := ExportReport{
		OutDir: outDir,
		Flows:  results,
	}
	for _, r := range results {
		report.TotalWritten += r.FilesWritten
		report.TotalSkipped += r.FilesSkipped
		report.TotalRemoved += r.FilesRemoved
		report.TotalConflicts += len(r.Conflicts)
	}
	return report, nil
}

// StatusRequest filters exported flows for sync status inspection.
type StatusRequest struct {
	Flow   string
	OutDir string
}

// PasteMistake identifies a recognizable copy-paste mistake detected in PAD's saved script.
type PasteMistake struct {
	Kind       string `json:"kind"`                  // "wrong_unit" or "appended"
	SourceUnit string `json:"source_unit,omitempty"` // Local unit whose code appears in PAD here (for "wrong_unit")
}

// UnitStatus reports the sync state of a single exported Robin unit.
type UnitStatus struct {
	Name    string        `json:"name"`
	RelPath string        `json:"rel_path"`
	State   UnitState     `json:"state"`
	Hint    string        `json:"hint,omitempty"`
	Mistake *PasteMistake `json:"mistake,omitempty"`
}

// FlowStatus groups unit sync states for an exported flow folder.
type FlowStatus struct {
	FlowID   string       `json:"flow_id,omitempty"`
	FlowName string       `json:"flow_name"`
	Dir      string       `json:"dir"`
	Units    []UnitStatus `json:"units"`
}

// StatusSummary aggregates unit counts by state across all inspected flows.
type StatusSummary struct {
	Synced   int `json:"synced"`
	Modified int `json:"modified"`
	Conflict int `json:"conflict"`
	Outdated int `json:"outdated"`
	New      int `json:"new"`
}

// StatusReport summarizes sync status across one or more exported flows.
type StatusReport struct {
	OutDir  string        `json:"out_dir"`
	Flows   []FlowStatus  `json:"flows"`
	Summary StatusSummary `json:"summary"`
}

// Status compares exported Robin units against .pad/sync-state.json and live PAD snapshots.
func (s *Service) Status(req StatusRequest) (StatusReport, error) {
	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return StatusReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}

	liveByID := make(map[string]workspace.FlowSnapshot)
	if wsDirs, err := s.searchDirs(); err == nil {
		if snaps, err := workspace.DiscoverMulti(wsDirs, nil); err == nil {
			for _, snap := range snaps {
				liveByID[strings.ToLower(strings.TrimSpace(snap.FlowID))] = snap
			}
		}
	}

	report := StatusReport{
		OutDir: outDir,
		Flows:  make([]FlowStatus, 0, len(flowDirs)),
	}

	for _, fd := range flowDirs {
		flowName := filepath.Base(fd)
		fs := FlowStatus{
			FlowName: flowName,
			Dir:      fd,
			Units:    []UnitStatus{},
		}

		syncState := exporter.LoadSyncState(fd)
		var liveUnits map[string]string
		var liveBodies map[string]string
		if meta, err := readFlowMetaFile(fd); err == nil {
			fs.FlowID = meta.FlowID
			if meta.FlowID != "" {
				if snap, ok := liveByID[strings.ToLower(strings.TrimSpace(meta.FlowID))]; ok {
					parsed := robin.Parse(snap.Script)
					liveUnits = map[string]string{
						"main.robin": exporter.HashContent([]byte(parsed.Main)),
					}
					liveBodies = map[string]string{
						"main.robin": normalizeCompare(parsed.Main),
					}
					for _, sf := range parsed.Subflows {
						san := exporter.SanitizeFileName(sf.Name, sf.Name)
						key := strings.ToLower("subflows/" + san + ".robin")
						liveUnits[key] = exporter.HashContent([]byte(sf.Body))
						liveBodies[key] = normalizeCompare(sf.Body)
					}
				}
			}
		}

		exported := listExportedUnits(fd)
		localUnits := make([]localUnitData, 0, len(exported))
		for _, u := range exported {
			raw, err := os.ReadFile(u.Path)
			if err != nil {
				continue
			}
			localUnits = append(localUnits, localUnitData{
				unit:     u,
				diskHash: exporter.HashContent(raw),
				diskBody: normalizeCompare(string(raw)),
			})
		}

		for _, lu := range localUnits {
			u := lu.unit
			diskHash := lu.diskHash
			relKey := strings.ToLower(u.RelPath)
			syncedHash, hasSynced := syncState.UnitHashes[u.RelPath]
			liveHash, hasLive := liveUnits[relKey]
			liveBody := liveBodies[relKey]

			localEdited := hasSynced && diskHash != syncedHash
			padChanged := hasLive && hasSynced && liveHash != syncedHash
			if !hasSynced && hasLive && diskHash != liveHash {
				localEdited = true
			}

			us := UnitStatus{
				Name:    u.Name,
				RelPath: u.RelPath,
			}
			if hasLive && diskHash != liveHash {
				us.Mistake = detectPasteMistake(lu, localUnits, liveHash, liveBody, localEdited)
			}
			switch {
			case !hasSynced && !hasLive:
				us.State = StateNew
				us.Hint = fmt.Sprintf("padc clip %q %q", flowName, u.Name)
				report.Summary.New++
			case localEdited && padChanged && diskHash != liveHash:
				us.State = StateConflict
				us.Hint = fmt.Sprintf("padc clip %q %q or padc export %q --force", flowName, u.Name, flowName)
				report.Summary.Conflict++
			case localEdited && (!hasLive || diskHash != liveHash):
				us.State = StateModified
				us.Hint = fmt.Sprintf("padc clip %q %q", flowName, u.Name)
				report.Summary.Modified++
			case padChanged && diskHash != liveHash:
				us.State = StateOutdated
				us.Hint = fmt.Sprintf("padc export %q", flowName)
				report.Summary.Outdated++
			default:
				us.State = StateSynced
				report.Summary.Synced++
			}
			fs.Units = append(fs.Units, us)
		}

		report.Flows = append(report.Flows, fs)
	}

	return report, nil
}

type localUnitData struct {
	unit     ExportedUnit
	diskHash string
	diskBody string
}

func detectPasteMistake(cur localUnitData, all []localUnitData, liveHash, liveBody string, localEdited bool) *PasteMistake {
	if liveBody != "" {
		var match *localUnitData
		matches := 0
		for i := range all {
			other := &all[i]
			if other.unit.RelPath == cur.unit.RelPath || other.diskBody == "" {
				continue
			}
			if other.diskHash == liveHash {
				match = other
				matches++
			}
		}
		if matches == 1 {
			return &PasteMistake{
				Kind:       "wrong_unit",
				SourceUnit: match.unit.Name,
			}
		}
	}

	if cur.diskBody != "" && len(liveBody) > len(cur.diskBody) {
		if strings.Count(liveBody, cur.diskBody) >= 2 {
			return &PasteMistake{Kind: "appended"}
		}
		if localEdited && strings.Contains(liveBody, cur.diskBody) {
			if rem := strings.Replace(liveBody, cur.diskBody, "", 1); strings.TrimSpace(rem) != "" {
				return &PasteMistake{Kind: "appended"}
			}
		}
	}
	return nil
}

// WatchRequest configures live watching and auto-exporting of local PAD directories.
type WatchRequest struct {
	Flow     string
	OutDir   string
	Clean    bool
	Force    bool
	Debounce time.Duration
}

// WatchEvent is emitted by Watch on the initial sync and after every detected PAD change.
type WatchEvent struct {
	Timestamp string        `json:"timestamp"`
	Trigger   string        `json:"trigger"`
	Report    *ExportReport `json:"report,omitempty"`
	Error     string        `json:"error,omitempty"`
}

// Watch performs an initial export and then monitors PAD local directories for changes until ctx is canceled.
func (s *Service) Watch(ctx context.Context, req WatchRequest, onEvent func(WatchEvent)) error {
	dirs, err := s.searchDirs()
	if err != nil {
		return err
	}
	if req.Debounce <= 0 {
		req.Debounce = 250 * time.Millisecond
	}

	runSync := func(trigger string) {
		report, err := s.Export(ExportRequest{
			Flow:   req.Flow,
			OutDir: req.OutDir,
			Clean:  req.Clean,
			Force:  req.Force,
		})
		ev := WatchEvent{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Trigger:   trigger,
		}
		if err != nil {
			ev.Error = err.Error()
		} else {
			ev.Report = &report
		}
		if onEvent != nil {
			onEvent(ev)
		}
	}

	runSync("initial")

	return watcher.WatchMulti(ctx, dirs, req.Debounce, func() {
		runSync("change")
	})
}
