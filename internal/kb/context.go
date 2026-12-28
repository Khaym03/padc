package kb

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/robin"
)

// ContextFile embeds an existing flow file in the AI Context Pack (useful for browser-based AIs).
type ContextFile struct {
	Path    string
	Content string
}

// ContextInput configures building a compact AI Context Pack for a flow.
type ContextInput struct {
	Modules               []string
	FlowName              string
	FlowID                string
	SummaryMarkdown       string
	TestsMarkdown         string
	SubflowScope          string // "global" or "local"; adds the matching rule for new subflows.
	Files                 []ContextFile
	IncludeResponseFormat bool
}

// ContextPack holds the rendered AI Context Pack and metadata.
type ContextPack struct {
	FlowName    string   `json:"flow_name,omitempty"`
	FlowID      string   `json:"flow_id,omitempty"`
	KBVersion   string   `json:"kb_version"`
	PADBuild    string   `json:"pad_build"`
	Modules     []string `json:"modules"`
	ActionCount int      `json:"action_count"`
	TypeCount   int      `json:"type_count"`
	Bytes       int      `json:"bytes"`
	Markdown    string   `json:"markdown,omitempty"`
}

// DetectModules scans Classic Robin scripts and returns sorted, deduplicated KB module names referenced.
func (idx *Index) DetectModules(scripts []string) []string {
	seen := make(map[string]string)
	for _, script := range scripts {
		scan := robin.Scan(script)
		for _, st := range scan.Statements {
			if st.Comment {
				continue
			}
			stmt := strings.TrimSpace(st.Bare)
			if after, ok := strings.CutPrefix(stmt, "DISABLE "); ok {
				stmt = strings.TrimSpace(after)
			}
			action := robin.ParseAction(stmt)
			if action.ID == "" {
				continue
			}
			mod, _, ok := strings.Cut(action.ID, ".")
			if !ok {
				continue
			}
			key := strings.ToLower(mod)
			if _, exists := seen[key]; exists {
				continue
			}
			if acts := idx.byModule[key]; len(acts) > 0 {
				seen[key] = acts[0].Module
			}
		}
	}

	out := make([]string, 0, len(seen))
	for _, name := range seen {
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return out
}

// BuildContext generates a compact Markdown AI Context Pack combining template-filler rules,
// relevant TypeReference entries, selected KB modules, and project grounding from flow.summary.md.
func (idx *Index) BuildContext(in ContextInput) ContextPack {
	resolvedMods := make([]string, 0, len(in.Modules))
	seenMod := make(map[string]struct{})
	for _, m := range in.Modules {
		key := strings.ToLower(strings.TrimSpace(m))
		if key == "" {
			continue
		}
		if _, dup := seenMod[key]; dup {
			continue
		}
		if acts := idx.byModule[key]; len(acts) > 0 {
			seenMod[key] = struct{}{}
			resolvedMods = append(resolvedMods, acts[0].Module)
		}
	}
	slices.SortFunc(resolvedMods, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})

	usedTypes := make(map[string]struct{})
	actionCount := 0
	for _, m := range resolvedMods {
		for _, a := range idx.byModule[strings.ToLower(m)] {
			actionCount++
			for _, p := range a.InputParams {
				usedTypes[strings.ToLower(p.Type)] = struct{}{}
			}
			for _, p := range a.OutputParams {
				usedTypes[strings.ToLower(p.Type)] = struct{}{}
			}
		}
	}

	matchedTypes := make([]TypeEntry, 0, len(usedTypes))
	for _, te := range idx.typeRef.Types {
		if _, ok := usedTypes[strings.ToLower(te.Type)]; ok || strings.EqualFold(te.Category, "value") {
			matchedTypes = append(matchedTypes, te)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# padc AI Context Pack — Classic Robin\n\n")
	if in.FlowName != "" {
		fmt.Fprintf(&b, "- **Flow:** `%s`\n", in.FlowName)
	}
	if in.FlowID != "" {
		fmt.Fprintf(&b, "- **Flow ID:** `%s`\n", in.FlowID)
	}
	fmt.Fprintf(&b, "- **Action KB:** `v%s` (PAD build `%s`, source `%s`)\n", idx.info.Version, idx.info.PADBuild, idx.info.Source)
	if len(resolvedMods) > 0 {
		fmt.Fprintf(&b, "- **Modules (%d):** %s (%d actions)\n\n", len(resolvedMods), strings.Join(resolvedMods, ", "), actionCount)
	} else {
		b.WriteString("- **Modules:** (none selected)\n\n")
	}

	if prompt := strings.TrimSpace(idx.prompt); prompt != "" {
		b.WriteString("## Template-Filler Rules\n\n")
		b.WriteString(prompt)
		b.WriteString("\n\n")
	}

	switch in.SubflowScope {
	case "global":
		b.WriteString("## Subflow Scope\n\nThe user prefers **global** subflows. New subflows take no input or output parameters: they share the flow's variables, so keep every variable name unique. Do not change the scope of existing subflows unless asked.\n\n")
	case "local":
		b.WriteString("## Subflow Scope\n\nThe user prefers **local** subflows. List the input and output parameters of every new subflow so they can be created in PAD. Do not change the scope of existing subflows unless asked.\n\n")
	}

	if summary := strings.TrimSpace(in.SummaryMarkdown); summary != "" {
		b.WriteString("## Project Grounding (`flow.summary.md`)\n\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}

	if testsMD := strings.TrimSpace(in.TestsMarkdown); testsMD != "" {
		b.WriteString("## Existing PAD Test Cases\n\n")
		b.WriteString(testsMD)
		b.WriteString("\n\n")
	}

	if len(matchedTypes) > 0 {
		b.WriteString("## Relevant Parameter Types\n\n")
		b.WriteString("| Type | Format | Example | Description |\n")
		b.WriteString("| :--- | :--- | :--- | :--- |\n")
		for _, te := range matchedTypes {
			fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s |\n",
				te.Type, te.Format, te.Example, strings.ReplaceAll(te.Description, "|", `\|`))
		}
		b.WriteString("\n")
	}

	if len(resolvedMods) > 0 {
		b.WriteString("## Action Reference\n\n")
		for _, m := range resolvedMods {
			acts := idx.byModule[strings.ToLower(m)]
			fmt.Fprintf(&b, "### %s (%d actions)\n\n", m, len(acts))
			for _, a := range acts {
				fmt.Fprintf(&b, "- **`%s`**", a.ActionID)
				if a.NeedsUISelector {
					b.WriteString(" _(needs UI selector)_")
				}
				b.WriteByte('\n')
				if a.Template != "" {
					fmt.Fprintf(&b, "  - Template: `%s`\n", a.Template)
				}
				if a.GoldenExample != "" {
					fmt.Fprintf(&b, "  - Example: `%s`\n", a.GoldenExample)
				}
				for _, p := range a.InputParams {
					if len(p.EnumValues) > 0 {
						fmt.Fprintf(&b, "  - Enum `%s` (%s): %s\n", p.Name, p.Type, strings.Join(p.EnumValues, ", "))
					}
				}
				if a.ErrorHandling != nil {
					if !a.ErrorHandling.OnError {
						b.WriteString("  - `ON ERROR`: unsupported\n")
					} else if len(a.ErrorHandling.Errors) > 0 {
						fmt.Fprintf(&b, "  - `ON ERROR`: %s\n", strings.Join(a.ErrorHandling.Errors, ", "))
					}
				}
			}
			b.WriteByte('\n')
		}
	}

	if len(in.Files) > 0 {
		b.WriteString("## Current Flow Files\n\n")
		for _, f := range in.Files {
			lang := fenceLangForPath(f.Path)
			fence := fenceForContent(f.Content)
			fmt.Fprintf(&b, "%s%s file=\"%s\"\n%s", fence, lang, f.Path, f.Content)
			if f.Content != "" && !strings.HasSuffix(f.Content, "\n") {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "%s\n\n", fence)
		}
	}

	if in.IncludeResponseFormat {
		b.WriteString("## Extra Action KB Reference\n\n")
		b.WriteString("If your environment can read GitHub repositories and you need an action module not listed above, check `skills/padc/SKILL.md` and `assets/kb/` in https://github.com/Khaym03/padc.\n\n")
		b.WriteString("## Output Format (for padc desktop import)\n\n")
		b.WriteString("Return every created or modified file as a complete Markdown code block with `file=\"<relative-path>\"` in the opening fence so the user can paste your response straight into **padc desktop**. Allowed paths: `main.robin`, `subflows/<Name>.robin`, `flow.io.json`, and `flow.summary.md`.\n\n")
		b.WriteString("Example:\n\n")
		b.WriteString("````markdown\n```robin file=\"subflows/Example.robin\"\n...\n```\n\n```robin file=\"main.robin\"\n...\n```\n\n```json file=\"flow.io.json\"\n{ ... }\n```\n````\n\n")
		b.WriteString("Only include files you created or changed, and always output each file's full content (not diffs or partial snippets).\n\n")
	}

	md := b.String()
	return ContextPack{
		FlowName:    in.FlowName,
		FlowID:      in.FlowID,
		KBVersion:   idx.info.Version,
		PADBuild:    idx.info.PADBuild,
		Modules:     resolvedMods,
		ActionCount: actionCount,
		TypeCount:   len(matchedTypes),
		Bytes:       len(md),
		Markdown:    md,
	}
}

func fenceLangForPath(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".json"):
		return "json"
	case strings.HasSuffix(lower, ".md"):
		return "markdown"
	default:
		return "robin"
	}
}

func fenceForContent(content string) string {
	maxRun := 2
	run := 0
	for i := 0; i < len(content); i++ {
		if content[i] == '`' {
			run++
			if run > maxRun {
				maxRun = run
			}
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", maxRun+1)
}
