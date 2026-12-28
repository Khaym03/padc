package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/workspace"
)

// KBSearchRequest configures searching the Classic Robin Action KB.
type KBSearchRequest struct {
	Query  string
	Module string
	Limit  int
}

// KBSearchReport wraps KB search results with active source metadata.
type KBSearchReport struct {
	Source  string            `json:"source"`
	Version string            `json:"version"`
	Query   string            `json:"query"`
	Module  string            `json:"module,omitempty"`
	Total   int               `json:"total"`
	Results []kb.SearchResult `json:"results"`
}

// KBUpdateRequest configures updating the local KB cache from GitHub.
type KBUpdateRequest struct {
	Tag string
}

// KBInfo returns metadata for the active (embedded or cached) Action KB.
func (s *Service) KBInfo() (kb.SourceInfo, error) {
	idx, err := s.loadKB()
	if err != nil {
		return kb.SourceInfo{}, err
	}
	return idx.Info(), nil
}

// KBModules lists all modules in the Action KB with their action counts.
func (s *Service) KBModules() ([]kb.ModuleSummary, error) {
	idx, err := s.loadKB()
	if err != nil {
		return nil, err
	}
	return idx.Modules(), nil
}

// KBSearch queries the Action KB with deterministic ranking.
func (s *Service) KBSearch(req KBSearchRequest) (KBSearchReport, error) {
	idx, err := s.loadKB()
	if err != nil {
		return KBSearchReport{}, err
	}
	hits := idx.Search(req.Query, kb.SearchOptions{
		Module: req.Module,
		Limit:  req.Limit,
	})
	info := idx.Info()
	return KBSearchReport{
		Source:  info.Source,
		Version: info.Version,
		Query:   req.Query,
		Module:  req.Module,
		Total:   len(hits),
		Results: hits,
	}, nil
}

// KBShow returns the full Action record for actionID or an error containing close suggestions.
func (s *Service) KBShow(actionID string) (*kb.Action, error) {
	idx, err := s.loadKB()
	if err != nil {
		return nil, err
	}
	act, ok := idx.Get(actionID)
	if !ok {
		sugg := idx.SuggestActionIDs(actionID, 3)
		if len(sugg) > 0 {
			return nil, fmt.Errorf("action %q not found in Action KB (did you mean: %s?)", actionID, strings.Join(sugg, ", "))
		}
		return nil, fmt.Errorf("action %q not found in Action KB", actionID)
	}
	return act, nil
}

// KBUpdate downloads a newer Action KB into the local cache directory.
func (s *Service) KBUpdate(ctx context.Context, req KBUpdateRequest) (kb.UpdateResult, error) {
	res, err := kb.Update(ctx, kb.UpdateOptions{
		CacheDir: s.opts.KBCacheDir,
		Tag:      req.Tag,
		BaseURL:  s.opts.KBBaseURL,
	})
	if err != nil {
		return kb.UpdateResult{}, err
	}
	return res, nil
}

// DetectFlowModules returns the Action KB modules referenced by the exported flow's scripts.
func (s *Service) DetectFlowModules(flow string) ([]string, error) {
	idx, err := s.loadKB()
	if err != nil {
		return nil, err
	}
	flowDir, _, err := s.resolveSingleFlowDir(flow)
	if err != nil {
		return nil, err
	}
	var scripts []string
	for _, u := range listExportedUnits(flowDir) {
		if raw, err := os.ReadFile(u.Path); err == nil {
			scripts = append(scripts, string(raw))
		}
	}
	return idx.DetectModules(scripts), nil
}

// ContextRequest configures generating an AI Context Pack for an exported flow.
type ContextRequest struct {
	Flow                  string
	OutDir                string // Exported flows directory
	Modules               []string
	Copy                  bool
	OutFile               string
	IncludeCode           bool
	IncludeResponseFormat bool
}

// ContextReport wraps the generated ContextPack plus delivery status.
type ContextReport struct {
	Pack    kb.ContextPack `json:"pack"`
	Copied  bool           `json:"copied"`
	OutFile string         `json:"out_file,omitempty"`
}

// BuildContext creates a compact AI Context Pack combining template-filler rules,
// relevant KB modules (explicit or auto-detected from the flow), and project grounding.
func (s *Service) BuildContext(req ContextRequest) (ContextReport, error) {
	if strings.TrimSpace(req.Flow) == "" {
		return ContextReport{}, fmt.Errorf("flow name or GUID is required")
	}

	idx, err := s.loadKB()
	if err != nil {
		return ContextReport{}, err
	}

	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return ContextReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return ContextReport{}, fmt.Errorf("exported flow %q not found in %q", req.Flow, outDir)
	}
	if len(flowDirs) > 1 {
		return ContextReport{}, fmt.Errorf("flow filter %q matched multiple flows; be more specific", req.Flow)
	}

	flowDir := flowDirs[0]
	flowName := filepath.Base(flowDir)
	flowID := ""
	if meta, err := readFlowMetaFile(flowDir); err == nil {
		if meta.FlowName != "" {
			flowName = meta.FlowName
		}
		flowID = meta.FlowID
	}

	summaryMD := ""
	if raw, err := os.ReadFile(filepath.Join(flowDir, "flow.summary.md")); err == nil {
		summaryMD = string(raw)
	}

	units := listExportedUnits(flowDir)
	modules := req.Modules
	if len(modules) == 0 {
		var scripts []string
		for _, u := range units {
			if raw, err := os.ReadFile(u.Path); err == nil {
				scripts = append(scripts, string(raw))
			}
		}
		modules = idx.DetectModules(scripts)
	}

	var files []kb.ContextFile
	if req.IncludeCode {
		ioPath := filepath.Join(flowDir, "flow.io.json")
		if raw, err := os.ReadFile(ioPath); err == nil {
			files = append(files, kb.ContextFile{Path: "flow.io.json", Content: string(raw)})
		}
		var unitFiles []kb.ContextFile
		for _, u := range units {
			if raw, err := os.ReadFile(u.Path); err == nil {
				unitFiles = append(unitFiles, kb.ContextFile{Path: filepath.ToSlash(u.RelPath), Content: string(raw)})
			}
		}
		slices.SortFunc(unitFiles, func(a, b kb.ContextFile) int {
			return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
		})
		files = append(files, unitFiles...)
	}

	testsFilter := flowID
	if testsFilter == "" {
		testsFilter = flowName
	}
	testsMD := ""
	if trep, err := s.ListTests(TestListRequest{Filter: testsFilter, OutDir: outDir}); err == nil && len(trep.Tests) > 0 {
		testsMD = formatTestsMarkdown(trep.Tests)
	}

	pack := idx.BuildContext(kb.ContextInput{
		FlowName:              flowName,
		FlowID:                flowID,
		Modules:               modules,
		SummaryMarkdown:       summaryMD,
		TestsMarkdown:         testsMD,
		SubflowScope:          s.opts.SubflowScope,
		Files:                 files,
		IncludeResponseFormat: req.IncludeResponseFormat,
	})

	rep := ContextReport{Pack: pack}
	if req.Copy {
		if err := s.opts.Clipboard.WriteText(pack.Markdown); err != nil {
			return ContextReport{}, err
		}
		rep.Copied = true
	}
	if strings.TrimSpace(req.OutFile) != "" {
		if err := workspace.WriteFileAtomic(req.OutFile, []byte(pack.Markdown), 0o644); err != nil {
			return ContextReport{}, err
		}
		rep.OutFile = req.OutFile
	}
	return rep, nil
}
