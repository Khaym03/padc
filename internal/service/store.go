package service

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/clippack"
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
