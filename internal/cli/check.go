package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
)

func newCheckCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var strict, noStatic bool
	cmd := &cobra.Command{
		Use:   "check [flow] [subflow]",
		Short: "Validate exported flows across SYNTAX, Action KB, REFS, and STATIC layers",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			flow, unit := "", ""
			if len(args) > 0 {
				flow = args[0]
			}
			if len(args) > 1 {
				unit = args[1]
			}
			rep, err := svc.Check(service.CheckRequest{
				Flow:     flow,
				Unit:     unit,
				OutDir:   ov.outDir,
				Strict:   strict,
				NoStatic: noStatic,
			})
			if err != nil {
				return DomainError(err)
			}

			if opts.JSON {
				if err := writeJSON(opts.Out, rep); err != nil {
					return DomainError(err)
				}
				if !rep.Passed {
					return SilentExitError(ExitError)
				}
				return nil
			}

			for _, f := range rep.Flows {
				status := "PASS"
				if f.ErrorCount > 0 {
					status = "FAIL"
				} else if f.WarningCount > 0 {
					status = "WARN"
				}
				_, _ = fmt.Fprintf(opts.Out, "%s  %s (%d error(s), %d warning(s))\n",
					status, f.FlowName, f.ErrorCount, f.WarningCount)
				for _, d := range f.FlowDiagnostics {
					printDiagnostic(opts, d)
				}
				for _, u := range f.Units {
					for _, d := range u.Diagnostics {
						printDiagnostic(opts, d)
					}
				}
			}

			if !rep.Passed {
				return SilentExitError(ExitError)
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().BoolVar(&strict, "strict", false, "Fail with exit code 1 on static analysis warnings")
	cmd.Flags().BoolVar(&noStatic, "no-static", false, "Skip Microsoft PAD static analysis warnings (Layer 3b)")
	return cmd
}

func printDiagnostic(opts *Options, d robin.Diagnostic) {
	loc := d.File
	if loc == "" {
		loc = d.Unit
	}
	if d.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, d.Line)
	}
	_, _ = fmt.Fprintf(opts.Out, "  [%s/%s] %s (%s): %s\n", d.Layer, d.Severity, loc, d.Rule, d.Message)
	if d.Suggestion != "" {
		_, _ = fmt.Fprintf(opts.Out, "      hint: %s\n", d.Suggestion)
	}
}
