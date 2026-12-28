// Package cli defines the Cobra command tree and exit-code contract for padc.
package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui"
	"github.com/Khaym03/padc/internal/version"
)

// serviceOverrides carries per-command flag overrides passed when constructing a Service.
type serviceOverrides struct {
	outDir          string
	workspaceDir    string
	debuggerTempDir string
	noDebuggerTemp  bool
}

// Options holds shared flags and I/O streams injected into CLI commands.
type Options struct {
	JSON           bool
	In             io.Reader
	Out            io.Writer
	Err            io.Writer
	ServiceFactory func(cfg config.Config, ov serviceOverrides) *service.Service
}

func (o *Options) newService(ov serviceOverrides) (*service.Service, error) {
	cfg := config.Default()
	if cfgPath, err := config.DefaultPath(); err == nil {
		loaded, err := config.Load(cfgPath)
		if err != nil {
			return nil, err
		}
		cfg = loaded
	}

	if o.ServiceFactory != nil {
		return o.ServiceFactory(cfg, ov), nil
	}

	sopts := service.DefaultOptions()
	if prefsPath, err := config.PreferencesPath(); err == nil {
		if prefs, err := config.LoadPreferences(prefsPath); err == nil {
			sopts.SubflowScope = prefs.SubflowScope
		}
	}
	if strings.TrimSpace(ov.outDir) != "" {
		sopts.FlowsDir = ov.outDir
	} else if strings.TrimSpace(cfg.FlowsDir) != "" {
		sopts.FlowsDir = cfg.FlowsDir
	}
	if ov.noDebuggerTemp {
		sopts.IncludeDebuggerTemp = false
	}
	if strings.TrimSpace(ov.workspaceDir) != "" {
		dirs := []string{ov.workspaceDir}
		if !ov.noDebuggerTemp && strings.TrimSpace(ov.debuggerTempDir) != "" {
			dirs = append(dirs, ov.debuggerTempDir)
		}
		sopts.WorkspaceDirs = dirs
	} else if strings.TrimSpace(ov.debuggerTempDir) != "" {
		sopts.WorkspaceDirs = []string{ov.debuggerTempDir}
	}

	return service.New(sopts), nil
}

// writeJSON encodes v as clean indented JSON without HTML escaping or ANSI codes.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func addSourceFlags(cmd *cobra.Command, ov *serviceOverrides) {
	cmd.Flags().StringVar(&ov.outDir, "out", "", "Directory for exported flows (defaults to config flows_dir)")
	cmd.Flags().StringVar(&ov.workspaceDir, "workspace", "", "Override PAD Console\\Workspace directory")
	cmd.Flags().StringVar(&ov.debuggerTempDir, "debugger-temp", "", "Override PADDebuggerTemp directory")
	cmd.Flags().BoolVar(&ov.noDebuggerTemp, "no-debugger-temp", false, "Ignore %TEMP%\\PADDebuggerTemp")
}

// NewRootCmd constructs the root padc command tree.
func NewRootCmd(opts *Options) *cobra.Command {
	if opts == nil {
		opts = &Options{}
	}
	if opts.Out == nil {
		opts.Out = io.Discard
	}
	if opts.Err == nil {
		opts.Err = io.Discard
	}

	root := &cobra.Command{
		Use:           "padc",
		Short:         "Power Automate Desktop Classic Robin CLI & TUI",
		Version:       version.Get().String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if opts.JSON {
				return UsageError(errors.New("a subcommand is required with --json; run 'padc --help' to list commands"))
			}
			if isInteractiveTerminal(opts.Out) {
				cfg := config.Default()
				cfgPath, _ := config.DefaultPath()
				if cfgPath != "" {
					if loaded, err := config.Load(cfgPath); err == nil {
						cfg = loaded
					}
				}
				svc, err := opts.newService(serviceOverrides{})
				if err != nil {
					return DomainError(err)
				}
				if err := tui.Run(svc, cfg, cfgPath); err != nil {
					return DomainError(err)
				}
				return nil
			}
			return cmd.Help()
		},
	}

	root.SetOut(opts.Out)
	root.SetErr(opts.Err)
	root.PersistentFlags().BoolVar(&opts.JSON, "json", false, "Emit structured JSON output without ANSI codes")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return UsageError(err)
	})

	root.AddCommand(
		newVersionCmd(opts),
		newListCmd(opts),
		newExportCmd(opts),
		newStatusCmd(opts),
		newIOCmd(opts),
		newWatchCmd(opts),
		newClipCmd(opts),
		newLearnCmd(opts),
		newConnectionsCmd(opts),
		newAliasCmd(opts),
		newRenameCmd(opts),
		newCheckCmd(opts),
		newTestCmd(opts),
		newKBCmd(opts),
		newContextCmd(opts),
	)

	return root
}

// Execute runs the padc CLI with the provided args and streams, returning the process exit code.
func Execute(args []string, stdout, stderr io.Writer) int {
	return executeWithOptions(args, &Options{
		In:  os.Stdin,
		Out: stdout,
		Err: stderr,
	})
}

func executeWithOptions(args []string, opts *Options) int {
	root := NewRootCmd(opts)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}

	// Preserve JSON error formatting even when flag parsing failed before --json was bound.
	asJSON := opts.JSON || slices.Contains(args, "--json")

	if coded, ok := errors.AsType[*CodedError](err); ok {
		if !coded.Silent {
			writeError(opts.Err, asJSON, coded.Kind, coded.Err)
		}
		return coded.Code
	}

	if isCobraUsageError(err) {
		writeError(opts.Err, asJSON, "usage_error", err)
		return ExitUsage
	}

	writeError(opts.Err, asJSON, "domain_error", err)
	return ExitError
}

func isInteractiveTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func isCobraUsageError(err error) bool {
	msg := err.Error()
	return strings.HasPrefix(msg, "unknown command ") ||
		strings.HasPrefix(msg, "unknown flag:") ||
		strings.HasPrefix(msg, "unknown shorthand flag:") ||
		strings.HasPrefix(msg, "invalid argument ") ||
		strings.HasPrefix(msg, "accepts ") ||
		strings.HasPrefix(msg, "requires at least ") ||
		strings.HasPrefix(msg, "requires at most ")
}
