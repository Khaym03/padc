package service

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/controls"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/workspace"
)

// ConnectionsRequest configures listing merged cloud ConnectionReferences.
type ConnectionsRequest struct {
	OutDir string
}

// Connections returns all known ConnectionReferences merged across global, local, and exported flows.
func (s *Service) Connections(req ConnectionsRequest) ([]clippack.ConnectionRef, error) {
	merged := s.mergedGlobalConnections()
	outDir := s.effectiveFlowsDir(req.OutDir)
	if dirs, err := resolveExportedFlowDirs(outDir, ""); err == nil {
		for _, fd := range dirs {
			cm := clippack.LoadClipboardMeta(fd)
			merged = clippack.MergeConnectionRefs(merged, cm.ConnectionReferences)
		}
	}
	if merged == nil {
		merged = []clippack.ConnectionRef{}
	}
	return merged, nil
}

// AliasEntry represents a single FlowGUID -> friendly name mapping.
type AliasEntry struct {
	GUID string `json:"guid"`
	Name string `json:"name"`
}

// AliasListRequest selects global or local alias storage.
type AliasListRequest struct {
	Local bool
}

// AliasListResult contains the alias store path and sorted entries.
type AliasListResult struct {
	Path    string       `json:"path"`
	Aliases []AliasEntry `json:"aliases"`
}

// ListAliases returns sorted FlowGUID aliases from global or local storage.
func (s *Service) ListAliases(req AliasListRequest) (AliasListResult, error) {
	path := s.targetNamesPath(req.Local)
	aliases, err := workspace.LoadNameAliases(path)
	if err != nil {
		return AliasListResult{}, err
	}
	entries := make([]AliasEntry, 0, len(aliases))
	for guid, name := range aliases {
		entries = append(entries, AliasEntry{GUID: guid, Name: name})
	}
	slices.SortFunc(entries, func(a, b AliasEntry) int {
		return strings.Compare(a.GUID, b.GUID)
	})
	return AliasListResult{
		Path:    path,
		Aliases: entries,
	}, nil
}

// AliasSetRequest assigns a readable name to a FlowGUID.
type AliasSetRequest struct {
	GUID  string
	Name  string
	Local bool
}

// AliasSetResult describes the persisted alias mapping.
type AliasSetResult struct {
	Path string `json:"path"`
	GUID string `json:"guid"`
	Name string `json:"name"`
}

// SetAlias saves a FlowGUID -> Name mapping atomically to global or local storage.
func (s *Service) SetAlias(req AliasSetRequest) (AliasSetResult, error) {
	guid := strings.ToLower(strings.TrimSpace(req.GUID))
	name := strings.TrimSpace(req.Name)
	if guid == "" || name == "" {
		return AliasSetResult{}, fmt.Errorf("both FlowGUID and name are required")
	}

	path := s.targetNamesPath(req.Local)
	aliases, err := workspace.LoadNameAliases(path)
	if err != nil {
		return AliasSetResult{}, err
	}
	aliases[guid] = name
	if err := workspace.SaveNameAliases(path, aliases); err != nil {
		return AliasSetResult{}, err
	}
	return AliasSetResult{
		Path: path,
		GUID: guid,
		Name: name,
	}, nil
}

func (s *Service) targetNamesPath(local bool) string {
	if local || s.opts.GlobalNamesPath == "" {
		return s.opts.LocalNamesPath
	}
	return s.opts.GlobalNamesPath
}

// RenameFlowRequest assigns a human-readable alias and renames the exported flow folder on disk.
type RenameFlowRequest struct {
	Flow    string
	NewName string
	OutDir  string
	Local   bool
}

// RenameFlowReport summarizes the alias and folder rename operation.
type RenameFlowReport struct {
	FlowID     string `json:"flow_id,omitempty"`
	OldName    string `json:"old_name"`
	NewName    string `json:"new_name"`
	OldDir     string `json:"old_dir"`
	NewDir     string `json:"new_dir"`
	FolderName string `json:"folder_name"`
	AliasPath  string `json:"alias_path,omitempty"`
}

// RenameFlow persists a FlowGUID alias (global or local), renames the exported folder cleanly,
// and atomically updates flow.meta.json and flow.summary.md.
func (s *Service) RenameFlow(req RenameFlowRequest) (RenameFlowReport, error) {
	newName := strings.TrimSpace(req.NewName)
	if newName == "" {
		return RenameFlowReport{}, fmt.Errorf("new project name must not be empty")
	}
	if strings.TrimSpace(req.Flow) == "" {
		return RenameFlowReport{}, fmt.Errorf("flow name or GUID is required")
	}

	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return RenameFlowReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return RenameFlowReport{}, fmt.Errorf("exported flow %q not found in %q", req.Flow, outDir)
	}
	if len(flowDirs) > 1 {
		return RenameFlowReport{}, fmt.Errorf("flow filter %q matched multiple flows; be more specific", req.Flow)
	}

	oldDir := flowDirs[0]
	oldFolder := filepath.Base(oldDir)
	meta, metaErr := readFlowMetaFile(oldDir)

	flowID := ""
	oldName := oldFolder
	if metaErr == nil {
		flowID = strings.TrimSpace(meta.FlowID)
		if strings.TrimSpace(meta.FlowName) != "" {
			oldName = meta.FlowName
		}
	}

	folderName := exporter.SanitizeFileName(newName, oldFolder)
	newDir := filepath.Join(filepath.Dir(oldDir), folderName)

	// Guard against colliding with a different existing directory (case-only rename on Windows is allowed).
	if !strings.EqualFold(oldDir, newDir) {
		if _, err := os.Stat(newDir); err == nil {
			return RenameFlowReport{}, fmt.Errorf("target flow folder %q already exists", folderName)
		}
	}

	aliasPath := ""
	if flowID != "" {
		aliasRes, err := s.SetAlias(AliasSetRequest{
			GUID:  flowID,
			Name:  newName,
			Local: req.Local,
		})
		if err != nil {
			return RenameFlowReport{}, err
		}
		aliasPath = aliasRes.Path
	}

	if oldDir != newDir {
		if err := os.Rename(oldDir, newDir); err != nil {
			return RenameFlowReport{}, fmt.Errorf("rename flow directory %q -> %q: %w", oldDir, newDir, err)
		}
	}

	// Atomically update flow.meta.json and regenerate flow.summary.md so both TUI and AI see the new name.
	if metaErr == nil {
		meta.FlowName = newName
		if metaBytes, err := marshalPrettyJSON(meta); err == nil {
			if err := workspace.WriteFileAtomic(filepath.Join(newDir, "flow.meta.json"), metaBytes, 0o644); err != nil {
				return RenameFlowReport{}, err
			}
		}
		var uiSum *controls.Summary
		if rawCtrl, err := os.ReadFile(filepath.Join(newDir, ".pad", "controlRepo.appmask")); err == nil && len(rawCtrl) > 0 {
			uiSum, _ = controls.Summarize(string(rawCtrl))
		}
		cm := clippack.LoadClipboardMeta(newDir)
		md := exporter.RenderSummaryMarkdown(*meta, uiSum, cm.ConnectionReferences)
		if err := workspace.WriteFileAtomic(filepath.Join(newDir, "flow.summary.md"), []byte(md), 0o644); err != nil {
			return RenameFlowReport{}, err
		}
	}

	return RenameFlowReport{
		FlowID:     flowID,
		OldName:    oldName,
		NewName:    newName,
		OldDir:     oldDir,
		NewDir:     newDir,
		FolderName: folderName,
		AliasPath:  aliasPath,
	}, nil
}
