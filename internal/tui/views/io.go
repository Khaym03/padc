package views

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// IOKind classifies an entry shown in [3] I/O.
type IOKind int

const (
	IOKindInput IOKind = iota
	IOKindOutput
	IOKindSubflow
)

// Label returns the human-readable label for k.
func (k IOKind) Label() string {
	switch k {
	case IOKindInput:
		return "Input"
	case IOKindOutput:
		return "Output"
	case IOKindSubflow:
		return "Subflow"
	default:
		return ""
	}
}

// IOFilter filters entries visible in [3] I/O.
type IOFilter int

const (
	IOFilterAll IOFilter = iota
	IOFilterInputs
	IOFilterOutputs
	IOFilterSubflows
)

// Label returns the display label for f.
func (f IOFilter) Label() string {
	switch f {
	case IOFilterInputs:
		return "INPUTS"
	case IOFilterOutputs:
		return "OUTPUTS"
	case IOFilterSubflows:
		return "SUBFLOWS"
	default:
		return "ALL"
	}
}

// IOItem flattens one Main input, Main output, or subflow for navigation and copy.
type IOItem struct {
	Kind         IOKind
	Name         string
	ExternalName string
	Direction    string
	DataType     string
	Optional     bool
	DefaultValue string
	Description  string
	File         string
	Signature    string
	InputParams  []string
	OutputParams []string
	State        service.UnitState
	Source       string
}

// IOField represents one copyable metadata field shown in the right detail pane.
type IOField struct {
	Label string
	Value string
}

// IOView implements [3] I/O: centralized Main I/O & Subflow contract viewer with quick copy.
type IOView struct {
	report      *service.FlowIOReport
	activeFlow  string
	filter      IOFilter
	search      string
	items       []IOItem
	cursor      int
	fieldCursor int
}

// NewIOView constructs an empty IOView.
func NewIOView() *IOView {
	return &IOView{}
}

// SetData updates the underlying FlowIOReport and selects activeFlow (or the first available flow).
func (v *IOView) SetData(rep *service.FlowIOReport, activeFlow string) {
	v.report = rep
	if activeFlow != "" && v.hasFlow(activeFlow) {
		v.activeFlow = activeFlow
	} else if v.activeFlow == "" || !v.hasFlow(v.activeFlow) {
		if rep != nil && len(rep.Flows) > 0 {
			v.activeFlow = rep.Flows[0].FlowName
		} else {
			v.activeFlow = ""
		}
	}
	v.rebuild()
}

// SetActiveFlow switches the displayed flow if it exists in the current report.
func (v *IOView) SetActiveFlow(name string) {
	if name == "" || !v.hasFlow(name) {
		return
	}
	if strings.EqualFold(v.activeFlow, name) {
		return
	}
	v.activeFlow = name
	v.cursor = 0
	v.fieldCursor = 0
	v.rebuild()
}

// ActiveFlow returns the currently displayed flow name.
func (v *IOView) ActiveFlow() string {
	return v.activeFlow
}

// SetSearch filters visible items by name, external name, data type, or description.
func (v *IOView) SetSearch(q string) {
	v.search = strings.TrimSpace(strings.ToLower(q))
	v.cursor = 0
	v.fieldCursor = 0
	v.rebuild()
}

// CycleFilter rotates ALL -> INPUTS -> OUTPUTS -> SUBFLOWS -> ALL.
func (v *IOView) CycleFilter() string {
	v.filter = (v.filter + 1) % 4
	v.cursor = 0
	v.fieldCursor = 0
	v.rebuild()
	return v.filter.Label()
}

// SetFilter explicitly sets the active section filter.
func (v *IOView) SetFilter(f IOFilter) {
	v.filter = f
	v.cursor = 0
	v.fieldCursor = 0
	v.rebuild()
}

// Move moves the item cursor (left pane) or field cursor (right pane).
func (v *IOView) Move(delta int, focus FocusPane) {
	if focus == FocusRight {
		fields := v.SelectedFields()
		v.fieldCursor = ClampCursor(v.fieldCursor+delta, len(fields))
		return
	}
	v.cursor = ClampCursor(v.cursor+delta, len(v.items))
	v.fieldCursor = 0
}

// GoTop jumps to the first visible item (or 1-based row n).
func (v *IOView) GoTop(n int) {
	if n > 0 {
		v.cursor = ClampCursor(n-1, len(v.items))
	} else {
		v.cursor = 0
	}
	v.fieldCursor = 0
}

// GoBottom jumps to the last visible item.
func (v *IOView) GoBottom() {
	v.cursor = ClampCursor(len(v.items)-1, len(v.items))
	v.fieldCursor = 0
}

// SelectedItem returns the currently highlighted I/O or subflow item.
func (v *IOView) SelectedItem() (IOItem, bool) {
	if len(v.items) == 0 {
		return IOItem{}, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.items))
	return v.items[v.cursor], true
}

// SelectedFields returns the ordered copyable metadata fields for the selected item.
func (v *IOView) SelectedFields() []IOField {
	it, ok := v.SelectedItem()
	if !ok {
		return nil
	}
	fields := []IOField{{Label: "Name", Value: it.Name}}
	if it.Kind == IOKindSubflow {
		for _, p := range it.InputParams {
			fields = append(fields, IOField{Label: "Input", Value: p})
		}
		for _, p := range it.OutputParams {
			fields = append(fields, IOField{Label: "Output", Value: p})
		}
		if it.Description != "" {
			fields = append(fields, IOField{Label: "Description", Value: it.Description})
		}
		if it.File != "" {
			fields = append(fields, IOField{Label: "File", Value: it.File})
		}
		if it.Signature != "" {
			fields = append(fields, IOField{Label: "Signature", Value: it.Signature})
		}
		return fields
	}

	if it.ExternalName != "" {
		fields = append(fields, IOField{Label: "External Name", Value: it.ExternalName})
	}
	if it.DataType != "" {
		fields = append(fields, IOField{Label: "Data Type", Value: it.DataType})
	}
	optLabel := "Required"
	if it.Optional {
		optLabel = "Optional"
	}
	fields = append(fields, IOField{Label: "Optional", Value: optLabel})
	if it.DefaultValue != "" {
		fields = append(fields, IOField{Label: "Default Value", Value: it.DefaultValue})
	}
	if it.Description != "" {
		fields = append(fields, IOField{Label: "Description", Value: it.Description})
	}
	return fields
}

// SelectedField returns the highlighted copyable field in the right pane.
func (v *IOView) SelectedField() (IOField, bool) {
	fields := v.SelectedFields()
	if len(fields) == 0 {
		return IOField{}, false
	}
	v.fieldCursor = ClampCursor(v.fieldCursor, len(fields))
	return fields[v.fieldCursor], true
}

// AdvanceField moves fieldCursor to the next field if available and returns it.
func (v *IOView) AdvanceField() (IOField, bool) {
	fields := v.SelectedFields()
	if len(fields) == 0 {
		return IOField{}, false
	}
	cur := ClampCursor(v.fieldCursor, len(fields))
	if cur+1 >= len(fields) {
		v.fieldCursor = cur
		return IOField{}, false
	}
	v.fieldCursor = cur + 1
	return fields[v.fieldCursor], true
}

func (v *IOView) hasFlow(name string) bool {
	if v.report == nil {
		return false
	}
	for _, f := range v.report.Flows {
		if strings.EqualFold(f.FlowName, name) {
			return true
		}
	}
	return false
}

func (v *IOView) activeContract() (service.FlowIOContract, bool) {
	if v.report == nil || v.activeFlow == "" {
		return service.FlowIOContract{}, false
	}
	for _, f := range v.report.Flows {
		if strings.EqualFold(f.FlowName, v.activeFlow) {
			return f, true
		}
	}
	return service.FlowIOContract{}, false
}

func (v *IOView) rebuild() {
	v.items = nil
	contract, ok := v.activeContract()
	if !ok {
		v.cursor = 0
		v.fieldCursor = 0
		return
	}

	matches := func(name, extName, dataType, desc string) bool {
		if v.search == "" {
			return true
		}
		hay := strings.ToLower(name + " " + extName + " " + dataType + " " + desc)
		return strings.Contains(hay, v.search)
	}

	if v.filter == IOFilterAll || v.filter == IOFilterInputs {
		for _, in := range contract.Inputs {
			if matches(in.Name, in.ExternalName, in.DataType, in.Description) {
				v.items = append(v.items, IOItem{
					Kind:         IOKindInput,
					Name:         in.Name,
					ExternalName: in.ExternalName,
					Direction:    in.Direction,
					DataType:     in.DataType,
					Optional:     in.Optional,
					DefaultValue: in.DefaultValue,
					Description:  in.Description,
					State:        in.State,
					Source:       in.Source,
				})
			}
		}
	}

	if v.filter == IOFilterAll || v.filter == IOFilterOutputs {
		for _, out := range contract.Outputs {
			if matches(out.Name, out.ExternalName, out.DataType, out.Description) {
				v.items = append(v.items, IOItem{
					Kind:         IOKindOutput,
					Name:         out.Name,
					ExternalName: out.ExternalName,
					Direction:    out.Direction,
					DataType:     out.DataType,
					Optional:     out.Optional,
					DefaultValue: out.DefaultValue,
					Description:  out.Description,
					State:        out.State,
					Source:       out.Source,
				})
			}
		}
	}

	if v.filter == IOFilterAll || v.filter == IOFilterSubflows {
		for _, sf := range contract.Subflows {
			if matches(sf.Name, "", "", sf.Description) {
				v.items = append(v.items, IOItem{
					Kind:         IOKindSubflow,
					Name:         sf.Name,
					Direction:    "Subflow",
					Description:  sf.Description,
					File:         sf.File,
					Signature:    sf.Signature,
					InputParams:  sf.InputParams,
					OutputParams: sf.OutputParams,
					State:        sf.State,
					Source:       sf.Source,
				})
			}
		}
	}

	v.cursor = ClampCursor(v.cursor, len(v.items))
	v.fieldCursor = ClampCursor(v.fieldCursor, len(v.SelectedFields()))
}

// View renders the split-pane I/O & Subflows view.
func (v *IOView) View(width, height int, focus FocusPane, st theme.Styles) string {
	leftW := max(26, (width*42)/100)
	rightW := max(20, width-leftW-1)

	contract, hasContract := v.activeContract()
	left := v.renderLeft(contract, hasContract, leftW, height, focus, st)
	right := v.renderRight(contract, hasContract, rightW, height, focus, st)
	return SplitPane("", left, right, false, width, height, st)
}

func (v *IOView) renderLeft(contract service.FlowIOContract, hasContract bool, width, height int, focus FocusPane, st theme.Styles) string {
	var b strings.Builder
	titleFlow := v.activeFlow
	if titleFlow == "" {
		titleFlow = "No flow"
	}
	header := fmt.Sprintf(" %s I/O & Subflows [%s] (%d)", titleFlow, v.filter.Label(), len(v.items))
	b.WriteString(st.PaneTitle.Render(Truncate(header, width-1)))
	b.WriteByte('\n')

	usedHeaderLines := 1
	if hasContract && !contract.HasManifest {
		b.WriteString(st.Muted.Render(Truncate(" (no flow.io.json yet — reading flow.meta.json)", width-1)))
		b.WriteByte('\n')
		usedHeaderLines++
	}

	if !hasContract || len(v.items) == 0 {
		if !hasContract {
			b.WriteString(st.Muted.Render(" No exported flow selected."))
		} else {
			b.WriteString(st.Muted.Render(" No matching inputs, outputs, or subflows."))
		}
		return b.String()
	}

	counts := map[IOKind]int{}
	for _, it := range v.items {
		counts[it.Kind]++
	}

	type displayRow struct {
		isHeader bool
		text     string
		itemIdx  int
	}

	var rows []displayRow
	lastKind := IOKind(-1)
	selectedRow := 0
	for i, it := range v.items {
		if it.Kind != lastKind {
			lastKind = it.Kind
			label := ""
			switch it.Kind {
			case IOKindInput:
				label = fmt.Sprintf("INPUTS (%d)", counts[IOKindInput])
			case IOKindOutput:
				label = fmt.Sprintf("OUTPUTS (%d)", counts[IOKindOutput])
			case IOKindSubflow:
				label = fmt.Sprintf("SUBFLOWS (%d)", counts[IOKindSubflow])
			}
			rows = append(rows, displayRow{isHeader: true, text: label, itemIdx: -1})
		}
		if i == v.cursor {
			selectedRow = len(rows)
		}
		rows = append(rows, displayRow{itemIdx: i})
	}

	visible := max(1, height-usedHeaderLines)
	start, end := WindowSlice(len(rows), selectedRow, visible)

	for _, r := range rows[start:end] {
		if r.isHeader {
			b.WriteString(st.Muted.Bold(true).Render(Truncate(" ── "+r.text, width-1)))
			b.WriteByte('\n')
			continue
		}
		it := v.items[r.itemIdx]
		badge := BadgeForState(it.State, st)
		meta := ""
		if it.Kind != IOKindSubflow {
			opt := "REQ"
			if it.Optional {
				opt = "OPT"
			}
			if it.DataType != "" {
				meta = fmt.Sprintf(" · %s · %s", it.DataType, opt)
			} else {
				meta = " · " + opt
			}
		} else {
			meta = formatSubflowParamBadge(len(it.InputParams), len(it.OutputParams))
		}
		plainName := Truncate(it.Name+meta, max(8, width-8))
		prefix := "  "
		if r.itemIdx == v.cursor {
			prefix = "▸ "
		}
		line := prefix + badge + " " + plainName
		if r.itemIdx == v.cursor {
			if focus == FocusLeft {
				b.WriteString(st.ItemSelected.Width(width).Render(line))
			} else {
				b.WriteString(st.Item.Bold(true).Width(width).Render(line))
			}
		} else {
			b.WriteString(st.Item.Width(width).Render(line))
		}
		b.WriteByte('\n')
	}

	return strings.TrimRight(b.String(), "\n")
}

func (v *IOView) renderRight(contract service.FlowIOContract, hasContract bool, width, height int, focus FocusPane, st theme.Styles) string {
	it, ok := v.SelectedItem()
	if !hasContract || !ok {
		return st.Muted.Render(" Select an input, output, or subflow to inspect and copy metadata.")
	}

	var b strings.Builder
	badge := BadgeForState(it.State, st)
	heading := fmt.Sprintf(" %s  (%s)  %s", it.Name, it.Kind.Label(), badge)
	b.WriteString(st.DetailHeading.Render(Truncate(heading, width-1)))
	b.WriteByte('\n')

	sourceInfo := fmt.Sprintf(" source: %s", it.Source)
	if contract.Description != "" && it.Kind != IOKindSubflow {
		sourceInfo = fmt.Sprintf(" source: %s · flow: %s", it.Source, contract.FlowName)
	}
	b.WriteString(st.Muted.Render(Truncate(sourceInfo, width-1)))
	b.WriteByte('\n')

	actionBar := " Enter/yy copy · yd desc · yv default · l/Tab fields (Enter=copy+next)"
	if it.Kind == IOKindSubflow {
		actionBar = " Enter/yy copy name · l/Tab params (Enter=copy+next) · yd desc · fm filter"
	}
	b.WriteString(st.ActionBarStyle.Render(Truncate(actionBar, width-1)))
	b.WriteByte('\n')
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(4, width-1))))
	b.WriteByte('\n')

	fields := v.SelectedFields()
	keyW := 15
	valW := max(12, width-keyW-4)

	type fieldBlock struct {
		lines    []string
		selected bool
	}
	blocks := make([]fieldBlock, 0, len(fields))
	selectedLine := 0
	totalLines := 0
	activeFieldIdx := ClampCursor(v.fieldCursor, len(fields))

	for i, f := range fields {
		selected := focus == FocusRight && i == activeFieldIdx
		prefix := "  "
		if selected {
			prefix = "▸ "
		}
		wrapped := wrapText(f.Value, valW)
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		keyStyle := st.DetailKey
		switch f.Label {
		case "Input":
			keyStyle = st.BadgeNew
		case "Output":
			keyStyle = st.BadgeSynced
		}

		var fLines []string
		firstLine := fmt.Sprintf("%s%-*s %s", prefix, keyW, f.Label+":", wrapped[0])
		if selected {
			selectedLine = totalLines
			fLines = append(fLines, st.ItemSelected.Width(width).Render(firstLine))
		} else {
			fLines = append(fLines, keyStyle.Render(prefix+padRight(f.Label+":", keyW+1))+st.DetailValue.Render(wrapped[0]))
		}
		for _, cont := range wrapped[1:] {
			indent := strings.Repeat(" ", len(prefix)+keyW+1)
			if selected {
				fLines = append(fLines, st.ItemSelected.Width(width).Render(indent+cont))
			} else {
				fLines = append(fLines, st.DetailValue.Render(indent+cont))
			}
		}
		totalLines += len(fLines)
		blocks = append(blocks, fieldBlock{lines: fLines, selected: selected})
	}

	allLines := make([]string, 0, totalLines)
	for _, blk := range blocks {
		allLines = append(allLines, blk.lines...)
	}
	visible := max(1, height-4)
	start, end := WindowSlice(len(allLines), selectedLine, visible)
	for _, ln := range allLines[start:end] {
		b.WriteString(ln)
		b.WriteByte('\n')
	}

	return lipgloss.NewStyle().MaxHeight(height).Render(strings.TrimRight(b.String(), "\n"))
}

func formatSubflowParamBadge(inCount, outCount int) string {
	switch {
	case inCount > 0 && outCount > 0:
		return fmt.Sprintf(" · %din %dout", inCount, outCount)
	case inCount > 0:
		return fmt.Sprintf(" · %din", inCount)
	case outCount > 0:
		return fmt.Sprintf(" · %dout", outCount)
	default:
		return ""
	}
}

func padRight(s string, width int) string {
	r := []rune(s)
	if len(r) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(r))
}

func wrapText(s string, width int) []string {
	s = strings.TrimSpace(s)
	if s == "" || width <= 0 {
		return nil
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len([]rune(cur))+1+len([]rune(w)) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}
