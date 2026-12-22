package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/service"
)

func newListCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	cmd := &cobra.Command{
		Use:   "list [flow]",
		Short: "List local PAD flows discovered in Console\\Workspace and PADDebuggerTemp",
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
			items, err := svc.List(service.ListRequest{Flow: flow, OutDir: ov.outDir})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, items)
			}
			if len(items) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No local PAD flows found.")
				return err
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "FLOW\tGUID\tSUBFLOWS\tARGS\tLINES\tSOURCE\tMODIFIED")
			for _, it := range items {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
					it.FlowName, it.FlowID, it.Subflows, it.Arguments, it.Lines, it.ScriptSource, it.ModTime)
			}
			return tw.Flush()
		},
	}
	addSourceFlags(cmd, &ov)
	return cmd
}

func newExportCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var clean, force bool
	cmd := &cobra.Command{
		Use:   "export [flow]",
		Short: "Export local PAD flows to .robin files while protecting local edits",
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
			rep, err := svc.Export(service.ExportRequest{
				Flow:   flow,
				OutDir: ov.outDir,
				Clean:  clean,
				Force:  force,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			for _, f := range rep.Flows {
				_, _ = fmt.Fprintf(opts.Out, "%s -> %s (written=%d skipped=%d removed=%d conflicts=%d)\n",
					f.FlowName, f.Dir, f.FilesWritten, f.FilesSkipped, f.FilesRemoved, len(f.Conflicts))
				for _, c := range f.Conflicts {
					_, _ = fmt.Fprintf(opts.Out, "  CONFLICT preserved: %s\n", c)
				}
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().BoolVar(&clean, "clean", false, "Remove stale subflow .robin files no longer in PAD")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite locally edited files and rewrite unchanged files")
	return cmd
}

func newStatusCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	cmd := &cobra.Command{
		Use:   "status [flow]",
		Short: "Show synchronization state of exported flows and subflows",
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
			rep, err := svc.Status(service.StatusRequest{Flow: flow, OutDir: ov.outDir})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if len(rep.Flows) == 0 {
				_, err := fmt.Fprintf(opts.Out, "No exported flows found in %q.\n", rep.OutDir)
				return err
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "FLOW\tUNIT\tSTATE\tNEXT STEP")
			shown := 0
			for _, f := range rep.Flows {
				for _, u := range f.Units {
					if u.State == service.StateSynced && flow == "" {
						continue
					}
					hint := u.Hint
					if hint == "" {
						hint = "-"
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", f.FlowName, u.Name, u.State, hint)
					shown++
				}
			}
			if shown == 0 {
				_, err := fmt.Fprintf(opts.Out, "All flows in %q are synced.\n", rep.OutDir)
				return err
			}
			return tw.Flush()
		},
	}
	addSourceFlags(cmd, &ov)
	return cmd
}

func newWatchCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var clean, force bool
	var debounceMS int
	cmd := &cobra.Command{
		Use:   "watch [flow]",
		Short: "Export and continuously watch local PAD directories for changes",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if debounceMS < 50 {
				return UsageError(fmt.Errorf("--debounce must be >= 50ms, got %d", debounceMS))
			}
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			flow := ""
			if len(args) > 0 {
				flow = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			err = svc.Watch(ctx, service.WatchRequest{
				Flow:     flow,
				OutDir:   ov.outDir,
				Clean:    clean,
				Force:    force,
				Debounce: time.Duration(debounceMS) * time.Millisecond,
			}, func(ev service.WatchEvent) {
				if opts.JSON {
					line, _ := json.Marshal(ev)
					_, _ = fmt.Fprintf(opts.Out, "%s\n", line)
					return
				}
				if ev.Error != "" {
					_, _ = fmt.Fprintf(opts.Err, "[%s] %s error: %s\n", ev.Timestamp, ev.Trigger, ev.Error)
					return
				}
				if ev.Report != nil {
					_, _ = fmt.Fprintf(opts.Out, "[%s] %s sync: %d flow(s), written=%d skipped=%d conflicts=%d\n",
						ev.Timestamp, ev.Trigger, len(ev.Report.Flows),
						ev.Report.TotalWritten, ev.Report.TotalSkipped, ev.Report.TotalConflicts)
				}
			})
			if err != nil && err != context.Canceled {
				return DomainError(err)
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().BoolVar(&clean, "clean", false, "Remove stale subflow .robin files")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite locally edited files")
	cmd.Flags().IntVar(&debounceMS, "debounce", 250, "Debounce window in milliseconds")
	return cmd
}

func formatSlice(items []string) string {
	return strings.Join(items, ", ")
}
