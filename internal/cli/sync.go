package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/service"
)

func newClipCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var noRepo, stripShots, bootstrap, allUnits, toStdout bool
	cmd := &cobra.Command{
		Use:   "clip <flow> [subflow]",
		Short: "Pack a flow unit with # [ControlRepository] and copy it to the clipboard",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			unit := ""
			if len(args) > 1 {
				unit = args[1]
			}
			rep, err := svc.Clip(service.ClipRequest{
				Flow:             args[0],
				Unit:             unit,
				OutDir:           ov.outDir,
				NoRepo:           noRepo,
				StripScreenshots: stripShots,
				Bootstrap:        bootstrap,
				All:              allUnits,
				ToStdout:         toStdout,
			})
			if err != nil {
				return DomainError(err)
			}

			if opts.JSON {
				if !toStdout {
					// Avoid dumping huge raw clipboard payloads into JSON status output unless --stdout was requested.
					for i := range rep.Units {
						rep.Units[i].Result.Payload = ""
					}
				}
				return writeJSON(opts.Out, rep)
			}

			for _, u := range rep.Units {
				writeClipIssues(opts.Err, rep.FlowName, u)
			}

			if rep.Checklist != nil {
				_, _ = fmt.Fprintf(opts.Out, "Bootstrap checklist for %s:\n", rep.FlowName)
				if len(rep.Checklist.Arguments) > 0 {
					_, _ = fmt.Fprintf(opts.Out, "  Variables (%d):\n", len(rep.Checklist.Arguments))
					for _, a := range rep.Checklist.Arguments {
						_, _ = fmt.Fprintf(opts.Out, "    - [%s / %s] %s\n", a.Direction, a.DataType, a.Name)
					}
				}
				if len(rep.Checklist.Subflows) > 0 {
					_, _ = fmt.Fprintf(opts.Out, "  Subflows (%d): %s\n", len(rep.Checklist.Subflows), formatSlice(rep.Checklist.Subflows))
				}
			}

			if rep.Note != "" {
				_, err := fmt.Fprintln(opts.Out, rep.Note)
				return err
			}

			if toStdout {
				for i, u := range rep.Units {
					if len(rep.Units) > 1 {
						_, _ = fmt.Fprintf(opts.Out, "=== [%d/%d] %s / %s ===\n", i+1, len(rep.Units), rep.FlowName, u.Name)
					}
					if _, err := io.WriteString(opts.Out, u.Result.Payload); err != nil {
						return err
					}
				}
				return nil
			}

			for _, u := range rep.Units {
				r := u.Result
				kb := float64(len(r.Payload)) / 1024.0
				_, _ = fmt.Fprintf(opts.Out, "Copied %s / %s (%.1f KB | %d screen(s), %d control(s), %d image(s), %d connection(s))\n",
					rep.FlowName, u.Name, kb, r.ScreensIncluded, r.ControlsIncluded, r.ImagesIncluded, r.ConnectionsIncluded)
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().BoolVar(&noRepo, "no-repo", false, "Emit empty ControlRepositorySymbols and ConnectionReferences")
	cmd.Flags().BoolVar(&stripShots, "strip-screenshots", false, "Strip ScreenShot payloads from pruned controls")
	cmd.Flags().Bool("force", false, "No-op kept for compatibility: validation issues no longer block packing")
	cmd.Flags().BoolVar(&bootstrap, "bootstrap", false, "Day-0 mode: emit checklist and stub missing UI lines with # TODO_CAPTURE_UI")
	cmd.Flags().BoolVar(&allUnits, "all", false, "Select all units instead of only locally modified units")
	cmd.Flags().BoolVar(&toStdout, "stdout", false, "Write packed payload(s) to stdout instead of copying to clipboard")
	return cmd
}

// writeClipIssues lists validation findings for a packed unit; they are warnings and never block the copy.
func writeClipIssues(w io.Writer, flowName string, u service.ClippedUnit) {
	r := u.Result
	summary := r.IssueSummary()
	if summary == "" {
		return
	}
	_, _ = fmt.Fprintf(w, "Warning: %s / %s has %s:\n", flowName, u.Name, summary)
	for _, iss := range r.LintIssues {
		_, _ = fmt.Fprintf(w, "  %s\n", iss.String())
	}
	for _, mc := range r.MissingControls {
		_, _ = fmt.Fprintf(w, "  [control] %s\n", mc.String())
	}
	for _, mi := range r.MissingImages {
		_, _ = fmt.Fprintf(w, "  [image] %s\n", mi.String())
	}
	for _, mconn := range r.MissingConnections {
		_, _ = fmt.Fprintf(w, "  [connection] %s\n", mconn.String())
	}
}

func newLearnCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var fromStdin, localOnly bool
	cmd := &cobra.Command{
		Use:   "learn [flow]",
		Short: "Absorb ControlRepository and ConnectionReferences from a PAD Designer Ctrl+C",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			flow := ""
			if len(args) > 0 {
				flow = args[0]
			}
			rawClip := ""
			if fromStdin {
				if opts.In == nil {
					return UsageError(errors.New("--stdin requires an input stream"))
				}
				data, err := io.ReadAll(opts.In)
				if err != nil {
					return DomainError(err)
				}
				rawClip = string(data)
			}
			rep, err := svc.Learn(service.LearnRequest{
				Flow:         flow,
				OutDir:       ov.outDir,
				Local:        localOnly,
				RawClipboard: rawClip,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			_, _ = fmt.Fprintf(opts.Out, "Learned %d connection(s)", rep.ConnectionsLearned)
			if rep.ConnectionsFile != "" {
				_, _ = fmt.Fprintf(opts.Out, " -> %s", rep.ConnectionsFile)
			}
			_, _ = fmt.Fprintln(opts.Out)
			if rep.FlowDir != "" {
				_, _ = fmt.Fprintf(opts.Out, "Updated %s (+%d screen(s), +%d control(s), +%d image(s), summary_updated=%t)\n",
					rep.FlowDir, rep.ScreensAdded, rep.ControlsAdded, rep.ImagesAdded, rep.SummaryUpdated)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&ov.outDir, "out", "", "Directory for exported flows (defaults to config flows_dir)")
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "Read clipboard payload from stdin instead of native clipboard")
	cmd.Flags().BoolVar(&localOnly, "local", false, "Store learned connections in padc.connections.json instead of ~/.padc/")
	return cmd
}
