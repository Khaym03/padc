package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/service"
)

func newIOCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	cmd := &cobra.Command{
		Use:   "io [flow]",
		Short: "Inspect Main inputs/outputs and subflows (merging flow.io.json and flow.meta.json)",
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
			rep, err := svc.FlowIO(service.FlowIORequest{
				Flow:   flow,
				OutDir: ov.outDir,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if len(rep.Flows) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No exported flows found.")
				return err
			}
			for i, f := range rep.Flows {
				if i > 0 {
					_, _ = fmt.Fprintln(opts.Out)
				}
				_, _ = fmt.Fprintf(opts.Out, "Flow: %s", f.FlowName)
				if !f.HasManifest {
					_, _ = fmt.Fprint(opts.Out, " (no flow.io.json; showing flow.meta.json)")
				}
				_, _ = fmt.Fprintln(opts.Out)
				if f.Description != "" {
					_, _ = fmt.Fprintf(opts.Out, "Description: %s\n", f.Description)
				}

				tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
				if len(f.Inputs) > 0 {
					_, _ = fmt.Fprintln(tw, "\nINPUTS:")
					_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tOPT\tSTATE\tDESCRIPTION")
					for _, in := range f.Inputs {
						opt := "REQ"
						if in.Optional {
							opt = "OPT"
						}
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", in.Name, in.DataType, opt, in.State, in.Description)
					}
				}
				if len(f.Outputs) > 0 {
					_, _ = fmt.Fprintln(tw, "\nOUTPUTS:")
					_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tOPT\tSTATE\tDESCRIPTION")
					for _, out := range f.Outputs {
						opt := "REQ"
						if out.Optional {
							opt = "OPT"
						}
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", out.Name, out.DataType, opt, out.State, out.Description)
					}
				}
				if len(f.Subflows) > 0 {
					_, _ = fmt.Fprintln(tw, "\nSUBFLOWS:")
					_, _ = fmt.Fprintln(tw, "NAME\tSTATE\tINPUTS\tOUTPUTS\tDESCRIPTION")
					for _, sf := range f.Subflows {
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
							sf.Name,
							sf.State,
							strings.Join(sf.InputParams, ", "),
							strings.Join(sf.OutputParams, ", "),
							sf.Description,
						)
					}
				}
				if err := tw.Flush(); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&ov.outDir, "out", "", "Directory for exported flows (defaults to config flows_dir)")
	return cmd
}
