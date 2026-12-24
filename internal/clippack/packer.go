package clippack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

const controlRepoHeader = "# [ControlRepository][PowerAutomateDesktop]"

// ConnectionRef matches PAD Designer's exact clipboard JSON schema for ConnectionReferences.
type ConnectionRef struct {
	ConnectorID           string `json:"ConnectorId"`
	DisplayName           string `json:"DisplayName"`
	InternalID            string `json:"InternalId"`
	IsDisabled            bool   `json:"IsDisabled"`
	LogicalName           string `json:"LogicalName"`
	IsEmbedded            bool   `json:"IsEmbedded"`
	ConnectionName        string `json:"ConnectionName"`
	ConnectionDisplayName string `json:"ConnectionDisplayName"`
}

// ClipboardMeta is persisted in flows/<FlowName>/.pad/clipboard.meta.json.
type ClipboardMeta struct {
	ImportMetadata       robin.ImportMetadata `json:"import_metadata"`
	ConnectionReferences []ConnectionRef      `json:"connection_references,omitempty"`
}

// Options configures how a Robin unit is validated and packaged for the PAD Designer clipboard.
type Options struct {
	NoRepo                 bool // Emit empty ControlRepositorySymbols / ImageRepositorySymbol / ConnectionReferences
	StripScreenshots       bool // Set ScreenShot to null inside pruned controls to reduce clipboard payload size
	AllowMissingRefs       bool // Warn instead of failing when an appmask/imgrepo/connection ref is missing
	AutoResolveConnections bool // Rewrite Connection: 'AUTO' (or unresolved placeholder GUIDs) when a unique ConnectorId match exists
	BootstrapStubs         bool // Day-0 mode: comment out lines with unresolved appmask/imgrepo refs as `# TODO_CAPTURE_UI:` so the rest pastes cleanly
}

// StubbedLine records a line commented out during --bootstrap mode for manual UI capture in PAD Designer.
type StubbedLine struct {
	Line      int    `json:"line"`
	Reference string `json:"reference"`
}

// PackResult describes the validated, clipboard-ready payload produced by PackUnit.
type PackResult struct {
	Payload             string            `json:"payload,omitempty"`
	ControlRefsFound    int               `json:"control_refs_found"`
	ScreensIncluded     int               `json:"screens_included"`
	ControlsIncluded    int               `json:"controls_included"`
	ImageRefsFound      int               `json:"image_refs_found"`
	ImagesIncluded      int               `json:"images_included"`
	ConnRefsFound       int               `json:"conn_refs_found"`
	ConnectionsIncluded int               `json:"connections_included"`
	ConnectionsResolved int               `json:"connections_resolved"` // Count of placeholder/AUTO connections auto-resolved by ConnectorId
	StubbedLines        []StubbedLine     `json:"stubbed_lines,omitempty"`
	LintIssues          []robin.LintIssue `json:"lint_issues,omitempty"`
	MissingControls     []MissingRef      `json:"missing_controls,omitempty"`
	MissingImages       []MissingRef      `json:"missing_images,omitempty"`
	MissingConnections  []MissingRef      `json:"missing_connections,omitempty"`
}

// MissingRef captures an unresolved appmask[...], imgrepo[...], or cloud connector reference.
type MissingRef struct {
	Line        int      `json:"line"`
	Reference   string   `json:"reference"`
	Suggestions []string `json:"suggestions,omitempty"`
}

func (m MissingRef) String() string {
	base := fmt.Sprintf("línea %d: referencia no encontrada en repositorio: %s", m.Line, m.Reference)
	if len(m.Suggestions) > 0 {
		return fmt.Sprintf("%s (¿quisiste decir: %s?)", base, strings.Join(m.Suggestions, ", "))
	}
	return base
}

// IssueSummary describes syntax errors and unresolved references in a short, single-line form
// such as "2 errors, 1 missing ref". It returns "" when the unit is clean.
func (r PackResult) IssueSummary() string {
	errs := 0
	for _, iss := range r.LintIssues {
		if iss.Severity == robin.SeverityError {
			errs++
		}
	}
	var parts []string
	if errs > 0 {
		parts = append(parts, countLabel(errs, "error"))
	}
	if missing := len(r.MissingControls) + len(r.MissingImages) + len(r.MissingConnections); missing > 0 {
		parts = append(parts, countLabel(missing, "missing ref"))
	}
	return strings.Join(parts, ", ")
}

func countLabel(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// HasBlockingErrors reports whether validation found any syntax error or unresolved control/image reference.
// MissingConnections are reported separately because PAD may still reject cloud actions if omitted,
// so callers can surface a clear error or allow -force.
func (r PackResult) HasBlockingErrors(allowMissing bool) bool {
	for _, iss := range r.LintIssues {
		if iss.Severity == robin.SeverityError {
			return true
		}
	}
	if !allowMissing && (len(r.MissingControls) > 0 || len(r.MissingImages) > 0 || len(r.MissingConnections) > 0) {
		return true
	}
	return false
}

// FlowAssets holds raw repository JSON files loaded from flows/<FlowName>/.pad/ (or a live workspace snapshot).
type FlowAssets struct {
	ControlRepoJSON      string
	ImageRepoJSON        string
	ImportMeta           robin.ImportMetadata
	ConnectionReferences []ConnectionRef
}

// LoadClipboardMeta reads flows/<FlowName>/.pad/clipboard.meta.json if present.
func LoadClipboardMeta(flowDir string) ClipboardMeta {
	meta := ClipboardMeta{
		ImportMetadata: robin.DefaultImportMetadata(),
	}
	b, err := os.ReadFile(filepath.Join(flowDir, ".pad", "clipboard.meta.json"))
	if err != nil {
		return meta
	}
	var parsed ClipboardMeta
	if err := json.Unmarshal(b, &parsed); err != nil {
		return meta
	}
	if parsed.ImportMetadata.Type == "" {
		parsed.ImportMetadata = robin.DefaultImportMetadata()
	}
	return parsed
}

// SaveClipboardMeta writes flows/<FlowName>/.pad/clipboard.meta.json atomically.
func SaveClipboardMeta(flowDir string, meta ClipboardMeta) error {
	b, err := marshalPrettyLF(meta)
	if err != nil {
		return err
	}
	return workspace.WriteFileAtomic(filepath.Join(flowDir, ".pad", "clipboard.meta.json"), b, 0o644)
}

// LoadFlowAssets reads raw lossless repositories from <flowDir>/.pad/.
func LoadFlowAssets(flowDir string) FlowAssets {
	cm := LoadClipboardMeta(flowDir)
	assets := FlowAssets{
		ImportMeta:           cm.ImportMetadata,
		ConnectionReferences: cm.ConnectionReferences,
	}
	padDir := filepath.Join(flowDir, ".pad")
	if b, err := os.ReadFile(filepath.Join(padDir, "controlRepo.appmask")); err == nil {
		assets.ControlRepoJSON = strings.TrimPrefix(string(b), "\uFEFF")
	}
	if b, err := os.ReadFile(filepath.Join(padDir, "imageRepo.imgrepo")); err == nil {
		assets.ImageRepoJSON = strings.TrimPrefix(string(b), "\uFEFF")
	}
	return assets
}

// MergeConnectionRefs merges two ConnectionRef slices deduplicating by InternalId (case-insensitive).
// Entries in incoming override existing ones with the same InternalId.
func MergeConnectionRefs(existing, incoming []ConnectionRef) []ConnectionRef {
	byID := make(map[string]int, len(existing)+len(incoming))
	out := make([]ConnectionRef, 0, len(existing)+len(incoming))
	for _, c := range existing {
		key := strings.ToLower(strings.TrimSpace(c.InternalID))
		if key == "" {
			continue
		}
		if idx, ok := byID[key]; ok {
			out[idx] = c
		} else {
			byID[key] = len(out)
			out = append(out, c)
		}
	}
	for _, c := range incoming {
		key := strings.ToLower(strings.TrimSpace(c.InternalID))
		if key == "" {
			continue
		}
		if idx, ok := byID[key]; ok {
			out[idx] = c
		} else {
			byID[key] = len(out)
			out = append(out, c)
		}
	}
	return out
}

// LoadGlobalConnections reads a shared JSON array of ConnectionRef entries (e.g. padc.connections.json).
func LoadGlobalConnections(path string) ([]ConnectionRef, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	b = []byte(strings.TrimPrefix(string(b), "\uFEFF"))
	var refs []ConnectionRef
	if err := json.Unmarshal(b, &refs); err != nil {
		return nil, fmt.Errorf("parse %q: %w", path, err)
	}
	return refs, nil
}

// SaveGlobalConnections writes the shared ConnectionRef cache JSON file atomically, creating parent dirs if needed.
func SaveGlobalConnections(path string, refs []ConnectionRef) error {
	b, err := marshalPrettyLF(refs)
	if err != nil {
		return err
	}
	return workspace.WriteFileAtomic(path, b, 0o644)
}

type clipboardFooter struct {
	ControlRepositorySymbols []controlRepoSymbol `json:"ControlRepositorySymbols"`
	ImageRepositorySymbol    imageRepoSymbol     `json:"ImageRepositorySymbol"`
	ConnectionReferences     []ConnectionRef     `json:"ConnectionReferences"`
}

type controlRepoSymbol struct {
	IgnoreImagesOnSerialization bool                 `json:"IgnoreImagesOnSerialization"`
	Repository                  string               `json:"Repository"`
	ImportMetadata              robin.ImportMetadata `json:"ImportMetadata"`
	Name                        string               `json:"Name"`
}

type imageRepoSymbol struct {
	Repository     string         `json:"Repository"`
	ImportMetadata map[string]any `json:"ImportMetadata"`
	Name           string         `json:"Name"`
}

// ParsedClipboard holds metadata extracted from a real PAD Designer clipboard payload.
type ParsedClipboard struct {
	ControlRepoJSON      string
	ImageRepoJSON        string
	ImportMeta           robin.ImportMetadata
	ConnectionReferences []ConnectionRef
}

// ParseClipboardFooter parses the `# [ControlRepository][PowerAutomateDesktop]` JSON block
// copied directly from PAD Designer so `learn-clip` can learn ConnectionReferences and repositories.
func ParseClipboardFooter(clipText string) (*ParsedClipboard, error) {
	_, after, ok := strings.Cut(clipText, controlRepoHeader)
	if !ok {
		return nil, fmt.Errorf("el texto no contiene el bloque %q (copia al menos una acción en PAD Designer con Ctrl+C)", controlRepoHeader)
	}
	jsonPart := strings.TrimSpace(after)
	var footer clipboardFooter
	if err := json.Unmarshal([]byte(jsonPart), &footer); err != nil {
		return nil, fmt.Errorf("JSON de ControlRepository inválido: %w", err)
	}

	out := &ParsedClipboard{
		ImportMeta:           robin.DefaultImportMetadata(),
		ConnectionReferences: footer.ConnectionReferences,
	}
	for _, sym := range footer.ControlRepositorySymbols {
		if sym.Name == "appmask" && strings.TrimSpace(sym.Repository) != "" {
			out.ControlRepoJSON = sym.Repository
			if sym.ImportMetadata.Type != "" {
				out.ImportMeta = sym.ImportMetadata
			}
			break
		}
	}
	if strings.TrimSpace(footer.ImageRepositorySymbol.Repository) != "" {
		out.ImageRepoJSON = footer.ImageRepositorySymbol.Repository
	}
	return out, nil
}

// PackUnit validates a single pasteable Robin unit (Main.robin or subflows/<Name>.robin),
// strips leading @SENSITIVE: lines, prunes controlRepo.appmask, imageRepo.imgrepo, and ConnectionReferences
// losslessly to only the referenced items, and appends PAD's exact `# [ControlRepository][PowerAutomateDesktop]` footer.
func PackUnit(robinCode string, assets FlowAssets, opts Options) (PackResult, error) {
	cleanCode := stripExistingFooter(robinCode)
	cleanCode = strings.ReplaceAll(cleanCode, "\r\n", "\n")
	cleanCode = strings.ReplaceAll(cleanCode, "\r", "\n")
	cleanCode = strings.TrimPrefix(cleanCode, "\uFEFF")
	cleanCode = stripLeadingSensitive(cleanCode)
	cleanCode = strings.TrimRight(cleanCode, "\n")

	res := PackResult{
		LintIssues: robin.LintUnit(cleanCode),
	}

	ctrlRefs := robin.ExtractControlRefs(cleanCode)
	imgRefs := robin.ExtractImageRefs(cleanCode)
	connUsages := robin.ExtractConnectionUsages(cleanCode)
	res.ControlRefsFound = len(ctrlRefs)
	res.ImageRefsFound = len(imgRefs)
	res.ConnRefsFound = len(connUsages)

	var ctrlSymbols []controlRepoSymbol
	if !opts.NoRepo && len(ctrlRefs) > 0 {
		prunedJSON, screensCount, ctrlsCount, missing, err := pruneControlRepo(assets.ControlRepoJSON, ctrlRefs, opts.StripScreenshots)
		if err != nil {
			return res, fmt.Errorf("procesar controlRepo.appmask: %w", err)
		}
		res.ScreensIncluded = screensCount
		res.ControlsIncluded = ctrlsCount
		res.MissingControls = missing

		if screensCount > 0 {
			importMeta := assets.ImportMeta
			if importMeta.Type == "" {
				importMeta = robin.DefaultImportMetadata()
			}
			ctrlSymbols = append(ctrlSymbols, controlRepoSymbol{
				IgnoreImagesOnSerialization: opts.StripScreenshots,
				Repository:                  prunedJSON,
				ImportMetadata:              importMeta,
				Name:                        "appmask",
			})
		}
	}
	if ctrlSymbols == nil {
		ctrlSymbols = []controlRepoSymbol{}
	}

	imgRepoStr := emptyImageRepoJSON()
	if !opts.NoRepo && len(imgRefs) > 0 {
		prunedImg, imgCount, missingImgs, err := pruneImageRepo(assets.ImageRepoJSON, imgRefs)
		if err != nil {
			return res, fmt.Errorf("procesar imageRepo.imgrepo: %w", err)
		}
		res.ImagesIncluded = imgCount
		res.MissingImages = missingImgs
		if prunedImg != "" {
			imgRepoStr = prunedImg
		}
	}

	// Day-0 Bootstrap mode: comment out ONLY lines with missing appmask/imgrepo refs (plus any attached ON ERROR block)
	// so the rest of the subflow pastes cleanly into PAD Designer on the first try.
	if opts.BootstrapStubs && (len(res.MissingControls) > 0 || len(res.MissingImages) > 0) {
		stubbedCode, stubbed := stubUnresolvedUILines(cleanCode, res.MissingControls, res.MissingImages)
		if len(stubbed) > 0 {
			cleanCode = stubbedCode
			res.StubbedLines = stubbed
			res.MissingControls = nil
			res.MissingImages = nil
			res.LintIssues = robin.LintUnit(cleanCode)
		}
	}

	connRefs := []ConnectionRef{}
	if !opts.NoRepo && len(connUsages) > 0 {
		connByID := make(map[string]ConnectionRef, len(assets.ConnectionReferences))
		connsByConnector := make(map[string][]ConnectionRef)
		for _, c := range assets.ConnectionReferences {
			connByID[strings.ToLower(strings.TrimSpace(c.InternalID))] = c
			cidKey := strings.ToLower(strings.TrimSpace(c.ConnectorID))
			if cidKey != "" {
				connsByConnector[cidKey] = append(connsByConnector[cidKey], c)
			}
		}

		// Optionally auto-resolve placeholder/AUTO connections when a unique match exists for ConnectorId.
		if opts.AutoResolveConnections {
			rewritten, resolvedCount := resolvePlaceholderConnections(cleanCode, connByID, connsByConnector)
			if resolvedCount > 0 {
				cleanCode = rewritten
				res.ConnectionsResolved = resolvedCount
				connUsages = robin.ExtractConnectionUsages(cleanCode)
			}
		}

		addedConn := make(map[string]struct{})
		seenMissingConn := make(map[string]struct{})
		for _, u := range connUsages {
			key := strings.ToLower(strings.TrimSpace(u.InternalID))
			if cr, ok := connByID[key]; ok {
				if _, dup := addedConn[key]; !dup {
					addedConn[key] = struct{}{}
					connRefs = append(connRefs, cr)
				}
				continue
			}
			if _, dup := seenMissingConn[key]; !dup {
				seenMissingConn[key] = struct{}{}
				desc := fmt.Sprintf("Connection '%s' (%s)", u.InternalID, u.ConnectorID)
				if u.DisplayName != "" {
					desc = fmt.Sprintf("Connection '%s' [%s]", u.InternalID, u.DisplayName)
				}
				var suggestions []string
				for _, cand := range connsByConnector[strings.ToLower(strings.TrimSpace(u.ConnectorID))] {
					suggestions = append(suggestions, fmt.Sprintf("%s (%s)", cand.InternalID, cand.DisplayName))
				}
				res.MissingConnections = append(res.MissingConnections, MissingRef{
					Line:        u.Line,
					Reference:   desc,
					Suggestions: suggestions,
				})
			}
		}
		res.ConnectionsIncluded = len(connRefs)
	}

	footer := clipboardFooter{
		ControlRepositorySymbols: ctrlSymbols,
		ImageRepositorySymbol: imageRepoSymbol{
			Repository:     imgRepoStr,
			ImportMetadata: map[string]any{},
			Name:           "imgrepo",
		},
		ConnectionReferences: connRefs,
	}

	var footerBuf bytes.Buffer
	enc := json.NewEncoder(&footerBuf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(footer); err != nil {
		return res, fmt.Errorf("serializar ControlRepository footer: %w", err)
	}

	// PAD expects Windows CRLF line endings and a blank line between the header marker and `{`.
	crlfCode := strings.ReplaceAll(cleanCode, "\n", "\r\n")
	crlfFooter := strings.ReplaceAll(strings.TrimRight(footerBuf.String(), "\n"), "\n", "\r\n")

	if crlfCode != "" {
		res.Payload = crlfCode + "\r\n\r\n" + controlRepoHeader + "\r\n\r\n" + crlfFooter + "\r\n"
	} else {
		res.Payload = controlRepoHeader + "\r\n\r\n" + crlfFooter + "\r\n"
	}

	return res, nil
}

func stripLeadingSensitive(s string) string {
	lines := strings.Split(s, "\n")
	start := 0
	for start < len(lines) {
		t := strings.TrimSpace(lines[start])
		if t == "" || strings.HasPrefix(t, "@SENSITIVE:") {
			start++
			continue
		}
		break
	}
	return strings.Join(lines[start:], "\n")
}

// resolvePlaceholderConnections rewrites External.InvokeCloudConnector lines whose Connection ID
// is missing from connByID (e.g. 'AUTO', 'PLACEHOLDER', or an unknown GUID) whenever there is a
// unique known ConnectionRef for that ConnectorId. It also updates or inserts @@connectionDisplayName.
func resolvePlaceholderConnections(code string, connByID map[string]ConnectionRef, byConnector map[string][]ConnectionRef) (string, int) {
	lines := strings.Split(code, "\n")
	out := make([]string, 0, len(lines))
	resolved := 0

	for i := range lines {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		stmt := trimmed
		if after, ok := strings.CutPrefix(stmt, "DISABLE "); ok {
			stmt = strings.TrimSpace(after)
		}
		if !strings.HasPrefix(stmt, "External.InvokeCloudConnector ") {
			out = append(out, line)
			continue
		}

		usages := robin.ExtractConnectionUsages(line)
		if len(usages) == 0 {
			out = append(out, line)
			continue
		}
		u := usages[0]
		if _, known := connByID[strings.ToLower(strings.TrimSpace(u.InternalID))]; known {
			out = append(out, line)
			continue
		}

		candidates := byConnector[strings.ToLower(strings.TrimSpace(u.ConnectorID))]
		if len(candidates) != 1 {
			out = append(out, line)
			continue
		}
		target := candidates[0]

		oldToken := fmt.Sprintf("Connection: '%s'", u.InternalID)
		newToken := fmt.Sprintf("Connection: '%s'", target.InternalID)
		if !strings.Contains(line, oldToken) {
			out = append(out, line)
			continue
		}
		newLine := strings.Replace(line, oldToken, newToken, 1)

		// Update preceding @@connectionDisplayName if present, or insert one at matching indentation.
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		displayLine := fmt.Sprintf("%s@@connectionDisplayName: '%s'", indent, escapeRobinSingle(target.DisplayName))
		updatedDisplay := false
		for back := len(out) - 1; back >= 0; back-- {
			bt := strings.TrimSpace(out[back])
			if bt == "" || strings.HasPrefix(bt, "#") {
				break
			}
			if strings.HasPrefix(bt, "@@connectionDisplayName:") {
				out[back] = displayLine
				updatedDisplay = true
				break
			}
			if !strings.HasPrefix(bt, "@@") {
				break
			}
		}
		if !updatedDisplay && target.DisplayName != "" {
			out = append(out, displayLine)
		}

		out = append(out, newLine)
		resolved++
	}

	return strings.Join(out, "\n"), resolved
}

func escapeRobinSingle(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

// stubUnresolvedUILines comments out lines with unresolved appmask/imgrepo references (and any directly
// attached ON ERROR ... END block) using `# TODO_CAPTURE_UI:` so PAD Designer accepts the rest of the paste.
func stubUnresolvedUILines(code string, missingCtrls, missingImgs []MissingRef) (string, []StubbedLine) {
	missingByLine := make(map[int]string)
	for _, m := range missingCtrls {
		if _, ok := missingByLine[m.Line]; !ok {
			missingByLine[m.Line] = m.Reference
		}
	}
	for _, m := range missingImgs {
		if _, ok := missingByLine[m.Line]; !ok {
			missingByLine[m.Line] = m.Reference
		}
	}

	lines := strings.Split(code, "\n")
	out := make([]string, 0, len(lines))
	var stubbed []StubbedLine

	for i := 0; i < len(lines); i++ {
		lineNum := i + 1
		ref, isMissing := missingByLine[lineNum]
		if !isMissing {
			out = append(out, lines[i])
			continue
		}

		indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
		trimmed := strings.TrimSpace(lines[i])
		out = append(out, fmt.Sprintf("%s# TODO_CAPTURE_UI (%s): %s", indent, ref, trimmed))
		stubbed = append(stubbed, StubbedLine{Line: lineNum, Reference: ref})

		// If the immediately following statement is an action-level `ON ERROR ... END`, comment it too
		// so we don't leave an orphan ON ERROR block.
		if i+1 < len(lines) {
			nextTrim := strings.TrimSpace(lines[i+1])
			if strings.HasPrefix(nextTrim, "ON ERROR") && !strings.HasPrefix(nextTrim, "ON BLOCK ERROR") {
				depth := 1
				i++
				out = append(out, fmt.Sprintf("%s# TODO_CAPTURE_UI (on-error): %s", indent, strings.TrimSpace(lines[i])))
				for depth > 0 && i+1 < len(lines) {
					i++
					curTrim := strings.TrimSpace(lines[i])
					out = append(out, fmt.Sprintf("%s# TODO_CAPTURE_UI (on-error): %s", indent, curTrim))
					if curTrim == "END" {
						depth--
					} else if strings.HasPrefix(curTrim, "IF ") || strings.HasPrefix(curTrim, "IF(") ||
						strings.HasPrefix(curTrim, "LOOP ") || strings.HasPrefix(curTrim, "SWITCH ") {
						depth++
					}
				}
			}
		}
	}

	return strings.Join(out, "\n"), stubbed
}

func stripExistingFooter(s string) string {
	before, _, ok := strings.Cut(s, controlRepoHeader)
	if !ok {
		return s
	}
	return strings.TrimRight(before, " \t\r\n")
}

func emptyImageRepoJSON() string {
	return "{\r\n  \"Folders\": [],\r\n  \"Images\": [],\r\n  \"Version\": 1\r\n}"
}

// pruneControlRepo losslessly filters a raw controlRepo.appmask JSON document so it contains
// only the Screens and Controls actually referenced by refs, preserving every original PAD field.
func pruneControlRepo(rawJSON string, refs []robin.ControlRef, stripScreenshots bool) (string, int, int, []MissingRef, error) {
	if strings.TrimSpace(rawJSON) == "" {
		missing := make([]MissingRef, 0, len(refs))
		for _, r := range refs {
			missing = append(missing, MissingRef{
				Line:      r.Line,
				Reference: r.Key(),
			})
		}
		return "", 0, 0, missing, nil
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		return "", 0, 0, nil, err
	}

	var rawScreens []json.RawMessage
	if scRaw, ok := root["Screens"]; ok {
		if err := json.Unmarshal(scRaw, &rawScreens); err != nil {
			return "", 0, 0, nil, fmt.Errorf("parse Screens: %w", err)
		}
	}

	type parsedControl struct {
		name string
		obj  map[string]json.RawMessage
	}
	type parsedScreen struct {
		name     string
		obj      map[string]json.RawMessage
		controls []parsedControl
		ctrlByNm map[string]int
	}

	screens := make([]parsedScreen, 0, len(rawScreens))
	screenByName := make(map[string]int, len(rawScreens))
	var allCandidates []string

	for _, rs := range rawScreens {
		var sObj map[string]json.RawMessage
		if err := json.Unmarshal(rs, &sObj); err != nil {
			continue
		}
		sName := unmarshalStringField(sObj["Name"])
		ps := parsedScreen{
			name:     sName,
			obj:      sObj,
			ctrlByNm: make(map[string]int),
		}
		if sName != "" {
			allCandidates = append(allCandidates, fmt.Sprintf("appmask['%s']", sName))
		}

		if cRaw, ok := sObj["Controls"]; ok {
			var rawCtrls []json.RawMessage
			if err := json.Unmarshal(cRaw, &rawCtrls); err == nil {
				for _, rc := range rawCtrls {
					var cObj map[string]json.RawMessage
					if err := json.Unmarshal(rc, &cObj); err != nil {
						continue
					}
					cName := unmarshalStringField(cObj["Name"])
					ps.ctrlByNm[cName] = len(ps.controls)
					ps.controls = append(ps.controls, parsedControl{name: cName, obj: cObj})
					allCandidates = append(allCandidates, fmt.Sprintf("appmask['%s']['%s']", sName, cName))
				}
			}
		}

		screenByName[sName] = len(screens)
		screens = append(screens, ps)
	}

	wantedScreens := make(map[int]map[int]struct{})
	var missing []MissingRef
	seenMissing := make(map[string]struct{})

	for _, ref := range refs {
		sIdx, ok := screenByName[ref.Screen]
		if !ok {
			mKey := fmt.Sprintf("%d:%s", ref.Line, ref.Key())
			if _, dup := seenMissing[mKey]; !dup {
				seenMissing[mKey] = struct{}{}
				missing = append(missing, MissingRef{
					Line:        ref.Line,
					Reference:   ref.Key(),
					Suggestions: suggestClosest(ref.Key(), allCandidates, 3),
				})
			}
			continue
		}

		if _, exists := wantedScreens[sIdx]; !exists {
			wantedScreens[sIdx] = make(map[int]struct{})
		}

		if ref.Control != "" {
			cIdx, ok := screens[sIdx].ctrlByNm[ref.Control]
			if !ok {
				mKey := fmt.Sprintf("%d:%s", ref.Line, ref.Key())
				if _, dup := seenMissing[mKey]; !dup {
					seenMissing[mKey] = struct{}{}
					screenCandidates := make([]string, 0, len(screens[sIdx].controls))
					for _, pc := range screens[sIdx].controls {
						screenCandidates = append(screenCandidates, fmt.Sprintf("appmask['%s']['%s']", ref.Screen, pc.name))
					}
					if len(screenCandidates) == 0 {
						screenCandidates = allCandidates
					}
					missing = append(missing, MissingRef{
						Line:        ref.Line,
						Reference:   ref.Key(),
						Suggestions: suggestClosest(ref.Key(), screenCandidates, 3),
					})
				}
				continue
			}
			wantedScreens[sIdx][cIdx] = struct{}{}
		}
	}

	if len(wantedScreens) == 0 {
		return "", 0, 0, missing, nil
	}

	outScreens := make([]map[string]json.RawMessage, 0, len(wantedScreens))
	totalControls := 0
	for sIdx, ps := range screens {
		ctrlSet, wanted := wantedScreens[sIdx]
		if !wanted {
			continue
		}
		clonedScreen := make(map[string]json.RawMessage, len(ps.obj))
		maps.Copy(clonedScreen, ps.obj)
		if stripScreenshots {
			clonedScreen["ScreenShot"] = json.RawMessage("null")
		}

		keptCtrls := make([]map[string]json.RawMessage, 0, len(ctrlSet))
		for cIdx, pc := range ps.controls {
			if _, ok := ctrlSet[cIdx]; !ok {
				continue
			}
			clonedCtrl := make(map[string]json.RawMessage, len(pc.obj))
			maps.Copy(clonedCtrl, pc.obj)
			if stripScreenshots {
				clonedCtrl["ScreenShot"] = json.RawMessage("null")
			}
			keptCtrls = append(keptCtrls, clonedCtrl)
			totalControls++
		}

		ctrlsBytes, err := marshalCompactRaw(keptCtrls)
		if err != nil {
			return "", 0, 0, missing, err
		}
		clonedScreen["Controls"] = ctrlsBytes
		outScreens = append(outScreens, clonedScreen)
	}

	screensBytes, err := marshalCompactRaw(outScreens)
	if err != nil {
		return "", 0, 0, missing, err
	}
	root["Screens"] = screensBytes

	pretty, err := marshalPrettyCRLF(root)
	if err != nil {
		return "", 0, 0, missing, err
	}
	return pretty, len(outScreens), totalControls, missing, nil
}

// pruneImageRepo losslessly filters a raw imageRepo.imgrepo JSON document to referenced images.
func pruneImageRepo(rawJSON string, refs []robin.ImageRef) (string, int, []MissingRef, error) {
	if strings.TrimSpace(rawJSON) == "" {
		missing := make([]MissingRef, 0, len(refs))
		for _, r := range refs {
			missing = append(missing, MissingRef{Line: r.Line, Reference: r.Key()})
		}
		return "", 0, missing, nil
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		return "", 0, nil, err
	}

	var rawImages []json.RawMessage
	if imRaw, ok := root["Images"]; ok {
		_ = json.Unmarshal(imRaw, &rawImages)
	}
	var rawFolders []json.RawMessage
	if fRaw, ok := root["Folders"]; ok {
		_ = json.Unmarshal(fRaw, &rawFolders)
	}

	imgByName := make(map[string]int, len(rawImages))
	var allImgCandidates []string
	for idx, ri := range rawImages {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(ri, &obj); err != nil {
			continue
		}
		name := unmarshalStringField(obj["Name"])
		imgByName[name] = idx
		allImgCandidates = append(allImgCandidates, fmt.Sprintf("imgrepo['%s']", name))
	}

	folderByName := make(map[string]int, len(rawFolders))
	for idx, rf := range rawFolders {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(rf, &obj); err != nil {
			continue
		}
		name := unmarshalStringField(obj["Name"])
		folderByName[name] = idx
	}

	keptImagesIdx := make(map[int]struct{})
	keptFoldersIdx := make(map[int]struct{})
	var missing []MissingRef

	for _, ref := range refs {
		if len(ref.Parts) == 1 {
			if idx, ok := imgByName[ref.Parts[0]]; ok {
				keptImagesIdx[idx] = struct{}{}
				continue
			}
			missing = append(missing, MissingRef{
				Line:        ref.Line,
				Reference:   ref.Key(),
				Suggestions: suggestClosest(ref.Key(), allImgCandidates, 3),
			})
		} else if len(ref.Parts) >= 2 {
			if fIdx, ok := folderByName[ref.Parts[0]]; ok {
				keptFoldersIdx[fIdx] = struct{}{}
				continue
			}
			missing = append(missing, MissingRef{
				Line:        ref.Line,
				Reference:   ref.Key(),
				Suggestions: suggestClosest(ref.Key(), allImgCandidates, 3),
			})
		}
	}

	outImages := make([]json.RawMessage, 0, len(keptImagesIdx))
	for idx, ri := range rawImages {
		if _, ok := keptImagesIdx[idx]; ok {
			outImages = append(outImages, ri)
		}
	}
	outFolders := make([]json.RawMessage, 0, len(keptFoldersIdx))
	for idx, rf := range rawFolders {
		if _, ok := keptFoldersIdx[idx]; ok {
			outFolders = append(outFolders, rf)
		}
	}

	imBytes, err := marshalCompactRaw(outImages)
	if err != nil {
		return "", 0, missing, err
	}
	fBytes, err := marshalCompactRaw(outFolders)
	if err != nil {
		return "", 0, missing, err
	}
	root["Images"] = imBytes
	root["Folders"] = fBytes

	pretty, err := marshalPrettyCRLF(root)
	if err != nil {
		return "", 0, missing, err
	}
	return pretty, len(outImages) + len(outFolders), missing, nil
}

func unmarshalStringField(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func marshalCompactRaw(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n")), nil
}

func marshalPrettyLF(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func marshalPrettyCRLF(v any) (string, error) {
	b, err := marshalPrettyLF(v)
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(string(b), "\n")
	return strings.ReplaceAll(s, "\n", "\r\n"), nil
}

func suggestClosest(target string, candidates []string, maxResults int) []string {
	if len(candidates) == 0 || maxResults <= 0 {
		return nil
	}
	type scored struct {
		val  string
		dist int
	}
	tLow := strings.ToLower(target)
	list := make([]scored, 0, len(candidates))
	for _, c := range candidates {
		cLow := strings.ToLower(c)
		d := levenshtein(tLow, cLow)
		if strings.Contains(cLow, tLow) || strings.Contains(tLow, cLow) {
			d = max(0, d-5)
		}
		list = append(list, scored{val: c, dist: d})
	}
	slices.SortFunc(list, func(a, b scored) int {
		if a.dist != b.dist {
			return a.dist - b.dist
		}
		return strings.Compare(a.val, b.val)
	})
	n := min(maxResults, len(list))
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, list[i].val)
	}
	return out
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}
