package kb

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	kbassets "github.com/Khaym03/padc/assets/kb"
	"github.com/Khaym03/padc/internal/workspace"
)

// Index holds an immutable, in-memory indexed Action KB and TypeReference.
type Index struct {
	info       SourceInfo
	kb         ActionKB
	typeRef    TypeReference
	prompt     string
	byID       map[string]*Action
	byModule   map[string][]*Action
	moduleSet  map[string]struct{}
	moduleList []ModuleSummary
	typeByName map[string]TypeEntry
}

// DefaultCacheDir returns <userConfigDir>\kb (typically %USERPROFILE%\.padc\kb).
func DefaultCacheDir() string {
	dir := workspace.DefaultUserConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "kb")
}

// LoadEmbedded builds an Index from the assets compiled into the binary.
func LoadEmbedded() (*Index, error) {
	kbRaw, err := kbassets.ActionKBJSON()
	if err != nil {
		return nil, err
	}
	trRaw, err := kbassets.TypeRefJSON()
	if err != nil {
		return nil, err
	}
	prompt, err := kbassets.PromptClassic()
	if err != nil {
		return nil, err
	}
	return buildIndex(kbRaw, trRaw, prompt, "embedded", "")
}

// Load returns the embedded KB unless cacheDir holds a valid cached KB newer than embedded.
func Load(cacheDir string) (*Index, error) {
	embedded, err := LoadEmbedded()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cacheDir) == "" {
		return embedded, nil
	}

	cachedKBRaw, ok := readCachedJSON(cacheDir, "action_kb.json.gz", "action_kb.json")
	if !ok {
		return embedded, nil
	}
	var cachedKB ActionKB
	if err := json.Unmarshal(cachedKBRaw, &cachedKB); err != nil || len(cachedKB.Actions) == 0 {
		return embedded, nil
	}
	if compareKBVersion(cachedKB.Version, cachedKB.PADBuild, embedded.info.Version, embedded.info.PADBuild) <= 0 {
		return embedded, nil
	}

	trRaw, trOK := readCachedJSON(cacheDir, "type_ref.json.gz", "type_ref.json")
	if !trOK {
		trRaw, _ = kbassets.TypeRefJSON()
	}
	prompt := embedded.prompt
	if pBytes, err := os.ReadFile(filepath.Join(cacheDir, "prompt_classic.md")); err == nil && len(bytes.TrimSpace(pBytes)) > 0 {
		prompt = string(pBytes)
	}

	cached, err := buildIndex(cachedKBRaw, trRaw, prompt, "cache", cacheDir)
	if err != nil {
		return embedded, nil
	}
	return cached, nil
}

func readCachedJSON(cacheDir, gzName, rawName string) ([]byte, bool) {
	gzPath := filepath.Join(cacheDir, gzName)
	if raw, err := os.ReadFile(gzPath); err == nil && len(raw) > 0 {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err == nil {
			defer func() { _ = gr.Close() }()
			if out, err := io.ReadAll(gr); err == nil && len(out) > 0 {
				return out, true
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(cacheDir, rawName)); err == nil && len(raw) > 0 {
		return raw, true
	}
	return nil, false
}

func buildIndex(kbRaw, trRaw []byte, prompt, source, cacheDir string) (*Index, error) {
	var parsedKB ActionKB
	if err := json.Unmarshal(kbRaw, &parsedKB); err != nil {
		return nil, fmt.Errorf("parse action KB JSON: %w", err)
	}
	if len(parsedKB.Actions) == 0 {
		return nil, fmt.Errorf("action KB contains no actions")
	}

	var parsedTR TypeReference
	if len(trRaw) > 0 {
		if err := json.Unmarshal(trRaw, &parsedTR); err != nil {
			return nil, fmt.Errorf("parse type reference JSON: %w", err)
		}
	}

	idx := &Index{
		kb:         parsedKB,
		typeRef:    parsedTR,
		prompt:     prompt,
		byID:       make(map[string]*Action, len(parsedKB.Actions)),
		byModule:   make(map[string][]*Action, len(parsedKB.Modules)),
		moduleSet:  make(map[string]struct{}, len(parsedKB.Modules)),
		typeByName: make(map[string]TypeEntry, len(parsedTR.Types)),
	}

	for i := range idx.kb.Actions {
		act := &idx.kb.Actions[i]
		idx.byID[strings.ToLower(act.ActionID)] = act
		modKey := strings.ToLower(act.Module)
		if modKey == "" {
			if prefix, _, ok := strings.Cut(act.ActionID, "."); ok {
				modKey = strings.ToLower(prefix)
				act.Module = prefix
			}
		}
		idx.byModule[modKey] = append(idx.byModule[modKey], act)
		idx.moduleSet[modKey] = struct{}{}
	}

	for _, mod := range parsedKB.Modules {
		idx.moduleSet[strings.ToLower(mod)] = struct{}{}
	}

	mods := make([]ModuleSummary, 0, len(idx.byModule))
	for modKey, acts := range idx.byModule {
		displayName := modKey
		if len(acts) > 0 && acts[0].Module != "" {
			displayName = acts[0].Module
		}
		mods = append(mods, ModuleSummary{
			Name:        displayName,
			ActionCount: len(acts),
		})
	}
	slices.SortFunc(mods, func(a, b ModuleSummary) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	idx.moduleList = mods

	for _, te := range parsedTR.Types {
		idx.typeByName[strings.ToLower(te.Type)] = te
	}

	idx.info = SourceInfo{
		Source:      source,
		Version:     parsedKB.Version,
		PADBuild:    parsedKB.PADBuild,
		ActionCount: len(parsedKB.Actions),
		ModuleCount: len(idx.moduleList),
		TypeCount:   len(parsedTR.Types),
		CacheDir:    cacheDir,
	}
	return idx, nil
}

// Info returns metadata about the active KB source.
func (idx *Index) Info() SourceInfo {
	return idx.info
}

// Get returns the action record matching actionID (case-insensitive).
func (idx *Index) Get(actionID string) (*Action, bool) {
	act, ok := idx.byID[strings.ToLower(strings.TrimSpace(actionID))]
	return act, ok
}

// HasModule reports whether module exists in the Action KB (case-insensitive).
func (idx *Index) HasModule(module string) bool {
	_, ok := idx.moduleSet[strings.ToLower(strings.TrimSpace(module))]
	return ok
}

// Modules returns the sorted list of modules with action counts.
func (idx *Index) Modules() []ModuleSummary {
	out := make([]ModuleSummary, len(idx.moduleList))
	copy(out, idx.moduleList)
	return out
}

// Types returns all entries in the embedded/cached TypeReference.
func (idx *Index) Types() []TypeEntry {
	out := make([]TypeEntry, len(idx.typeRef.Types))
	copy(out, idx.typeRef.Types)
	return out
}

// Prompt returns the Classic Robin template-filler prompt text.
func (idx *Index) Prompt() string {
	return idx.prompt
}

// compareKBVersion returns >0 if (vA, buildA) is newer than (vB, buildB), 0 if equal, <0 if older.
func compareKBVersion(vA, buildA, vB, buildB string) int {
	if c := compareSemver(vA, vB); c != 0 {
		return c
	}
	return strings.Compare(strings.TrimSpace(buildA), strings.TrimSpace(buildB))
}

func compareSemver(a, b string) int {
	pa := parseVersionParts(a)
	pb := parseVersionParts(b)
	for i := range max(len(pa), len(pb)) {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			return va - vb
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" {
		return nil
	}
	raw := strings.Split(v, ".")
	parts := make([]int, 0, len(raw))
	for _, r := range raw {
		num, err := strconv.Atoi(strings.TrimSpace(r))
		if err != nil {
			break
		}
		parts = append(parts, num)
	}
	return parts
}
