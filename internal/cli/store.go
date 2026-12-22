package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/service"
)

func newConnectionsCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	cmd := &cobra.Command{
		Use:   "connections",
		Short: "List merged cloud ConnectionReferences from global, local, and flow stores",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			refs, err := svc.Connections(service.ConnectionsRequest{OutDir: ov.outDir})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, refs)
			}
			if len(refs) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No connections registered yet. Run 'padc export' or 'padc learn'.")
				return err
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "CONNECTOR\tINTERNAL ID\tLOGICAL NAME\tDISPLAY NAME")
			for _, c := range refs {
				short := strings.TrimPrefix(c.ConnectorID, "/providers/Microsoft.PowerApps/apis/")
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", short, c.InternalID, c.LogicalName, c.DisplayName)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&ov.outDir, "out", "", "Directory for exported flows (defaults to config flows_dir)")
	return cmd
}

func newAliasCmd(opts *Options) *cobra.Command {
	var localOnly bool
	cmd := &cobra.Command{
		Use:   "alias [guid name]",
		Short: "List aliases or assign a friendly name to a FlowGUID",
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return UsageError(fmt.Errorf("expected 0 arguments (list) or 2 arguments (<guid> <name>), got %d", len(args)))
			}
			svc, err := opts.newService(serviceOverrides{})
			if err != nil {
				return DomainError(err)
			}
			if len(args) == 0 {
				res, err := svc.ListAliases(service.AliasListRequest{Local: localOnly})
				if err != nil {
					return DomainError(err)
				}
				if opts.JSON {
					return writeJSON(opts.Out, res)
				}
				if len(res.Aliases) == 0 {
					_, err := fmt.Fprintf(opts.Out, "No aliases registered in %s.\n", res.Path)
					return err
				}
				tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "GUID\tNAME")
				for _, a := range res.Aliases {
					_, _ = fmt.Fprintf(tw, "%s\t%s\n", a.GUID, a.Name)
				}
				return tw.Flush()
			}

			res, err := svc.SetAlias(service.AliasSetRequest{
				GUID:  args[0],
				Name:  args[1],
				Local: localOnly,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, res)
			}
			_, err = fmt.Fprintf(opts.Out, "Saved alias in %s: %s -> %q\n", res.Path, res.GUID, res.Name)
			return err
		},
	}
	cmd.Flags().BoolVar(&localOnly, "local", false, "Use project-local padc.names.json instead of ~/.padc/names.json")
	return cmd
}

func newRenameCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var localOnly bool
	cmd := &cobra.Command{
		Use:   "rename <flow> <new-name>",
		Short: "Rename an exported flow folder and persist its FlowGUID alias",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			rep, err := svc.RenameFlow(service.RenameFlowRequest{
				Flow:    args[0],
				NewName: args[1],
				OutDir:  ov.outDir,
				Local:   localOnly,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			_, err = fmt.Fprintf(opts.Out, "Renamed %q -> %q (%s)\n", rep.OldName, rep.NewName, rep.NewDir)
			return err
		},
	}
	cmd.Flags().StringVar(&ov.outDir, "out", "", "Directory for exported flows (defaults to config flows_dir)")
	cmd.Flags().BoolVar(&localOnly, "local", false, "Save alias to project-local padc.names.json instead of ~/.padc/names.json")
	return cmd
}
