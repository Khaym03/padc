package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/service"
)

func newKBCmd(opts *Options) *cobra.Command {
	kbCmd := &cobra.Command{
		Use:   "kb",
		Short: "Search, inspect, list modules, and update the Classic Robin Action KB",
	}
	kbCmd.AddCommand(
		newKBSearchCmd(opts),
		newKBShowCmd(opts),
		newKBModulesCmd(opts),
		newKBUpdateCmd(opts),
	)
	return kbCmd
}

func newKBSearchCmd(opts *Options) *cobra.Command {
	var module string
	var limit int
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search Classic Robin actions and selectors in the Action KB",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			query := ""
			if len(args) > 0 {
				query = args[0]
			}
			if query == "" && strings.TrimSpace(module) == "" {
				return UsageError(fmt.Errorf("provide a search query or --module"))
			}
			svc, err := opts.newService(serviceOverrides{})
			if err != nil {
				return DomainError(err)
			}
			rep, err := svc.KBSearch(service.KBSearchRequest{
				Query:  query,
				Module: module,
				Limit:  limit,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if len(rep.Results) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No matching actions found.")
				return err
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ACTION ID\tMODULE\tTEMPLATE")
			for _, r := range rep.Results {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", r.ActionID, r.Module, r.Template)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&module, "module", "", "Filter results to a specific PAD module")
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum number of results to return")
	return cmd
}

func newKBShowCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "show <actionId>",
		Short: "Show full specification for a Classic Robin action",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(serviceOverrides{})
			if err != nil {
				return DomainError(err)
			}
			act, err := svc.KBShow(args[0])
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, act)
			}
			_, _ = fmt.Fprintf(opts.Out, "%s (%s)\n", act.ActionID, act.Module)
			_, _ = fmt.Fprintf(opts.Out, "Template: %s\n", act.Template)
			if act.GoldenExample != "" {
				_, _ = fmt.Fprintf(opts.Out, "Example:  %s\n", act.GoldenExample)
			}
			if len(act.SiblingSelectors) > 0 {
				_, _ = fmt.Fprintf(opts.Out, "Siblings: %s\n", strings.Join(act.SiblingSelectors, ", "))
			}
			if act.ErrorHandling != nil {
				if !act.ErrorHandling.OnError {
					_, _ = fmt.Fprintln(opts.Out, "ON ERROR: unsupported")
				} else if len(act.ErrorHandling.Errors) > 0 {
					_, _ = fmt.Fprintf(opts.Out, "ON ERROR: %s\n", strings.Join(act.ErrorHandling.Errors, ", "))
				}
			}
			return nil
		},
	}
}

func newKBModulesCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "modules",
		Short: "List all modules in the Action KB",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			svc, err := opts.newService(serviceOverrides{})
			if err != nil {
				return DomainError(err)
			}
			mods, err := svc.KBModules()
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, mods)
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "MODULE\tACTIONS")
			for _, m := range mods {
				_, _ = fmt.Fprintf(tw, "%s\t%d\n", m.Name, m.ActionCount)
			}
			return tw.Flush()
		},
	}
}

func newKBUpdateCmd(opts *Options) *cobra.Command {
	var tag string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Download and cache a newer Classic Robin Action KB from GitHub",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := opts.newService(serviceOverrides{})
			if err != nil {
				return DomainError(err)
			}
			res, err := svc.KBUpdate(cmd.Context(), service.KBUpdateRequest{Tag: tag})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, res)
			}
			_, err = fmt.Fprintf(opts.Out, "Updated Action KB cache (%s): v%s -> v%s (%d actions, PAD %s)\n",
				res.CacheDir, res.PreviousVersion, res.NewVersion, res.ActionCount, res.PADBuild)
			return err
		},
	}
	cmd.Flags().StringVar(&tag, "tag", "", "Specific Git tag to fetch (defaults to main)")
	return cmd
}

func newContextCmd(opts *Options) *cobra.Command {
	var modulesCSV, outFile, flowsDir string
	var copyClip bool
	cmd := &cobra.Command{
		Use:   "context <flow>",
		Short: "Generate a compact AI Context Pack for an exported flow",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(serviceOverrides{outDir: flowsDir})
			if err != nil {
				return DomainError(err)
			}
			var modules []string
			for part := range strings.SplitSeq(modulesCSV, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					modules = append(modules, trimmed)
				}
			}
			rep, err := svc.BuildContext(service.ContextRequest{
				Flow:    args[0],
				OutDir:  flowsDir,
				Modules: modules,
				Copy:    copyClip,
				OutFile: outFile,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if outFile != "" || copyClip {
				_, _ = fmt.Fprintf(opts.Out, "Generated AI Context Pack for %s (%d modules, %d actions, %d bytes)",
					rep.Pack.FlowName, len(rep.Pack.Modules), rep.Pack.ActionCount, rep.Pack.Bytes)
				if copyClip {
					_, _ = fmt.Fprint(opts.Out, " [copied]")
				}
				if outFile != "" {
					_, _ = fmt.Fprintf(opts.Out, " -> %s", outFile)
				}
				_, _ = fmt.Fprintln(opts.Out)
				return nil
			}
			_, err = fmt.Fprint(opts.Out, rep.Pack.Markdown)
			return err
		},
	}
	cmd.Flags().StringVar(&modulesCSV, "modules", "", "Comma-separated KB modules (auto-detected if omitted)")
	cmd.Flags().BoolVar(&copyClip, "copy", false, "Copy the generated Context Pack to the clipboard")
	cmd.Flags().StringVar(&outFile, "out", "", "Write the generated Context Pack to a file")
	cmd.Flags().StringVar(&flowsDir, "flows-dir", "", "Directory for exported flows (defaults to config flows_dir)")
	return cmd
}
