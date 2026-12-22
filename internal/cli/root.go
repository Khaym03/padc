// Package cli defines the Cobra command tree and exit-code contract for padc.
package cli

import (
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Khaym03/padc/internal/version"
)

// Options holds shared flags and I/O streams injected into CLI commands.
type Options struct {
	JSON bool
	Out  io.Writer
	Err  io.Writer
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
			// Phase 3 will launch the interactive TUI here when attached to a TTY.
			return cmd.Help()
		},
	}

	root.SetOut(opts.Out)
	root.SetErr(opts.Err)
	root.PersistentFlags().BoolVar(&opts.JSON, "json", false, "Emit structured JSON output without ANSI codes")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return UsageError(err)
	})

	root.AddCommand(newVersionCmd(opts))

	return root
}

// Execute runs the padc CLI with the provided args and streams, returning the process exit code.
func Execute(args []string, stdout, stderr io.Writer) int {
	opts := &Options{
		Out: stdout,
		Err: stderr,
	}
	root := NewRootCmd(opts)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}

	// Preserve JSON error formatting even when flag parsing failed before --json was bound.
	asJSON := opts.JSON || slices.Contains(args, "--json")

	if coded, ok := errors.AsType[*CodedError](err); ok {
		writeError(stderr, asJSON, coded.Kind, coded.Err)
		return coded.Code
	}

	if isCobraUsageError(err) {
		writeError(stderr, asJSON, "usage_error", err)
		return ExitUsage
	}

	writeError(stderr, asJSON, "domain_error", err)
	return ExitError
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
