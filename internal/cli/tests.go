package cli

import (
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

func newTestCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Discover, scaffold, run, and inspect Power Automate Desktop test cases",
	}
	cmd.AddCommand(
		newTestListCmd(opts),
		newTestStatusCmd(opts),
		newTestRunCmd(opts),
		newTestScaffoldCmd(opts),
	)
	return cmd
}

func newTestListCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var resultsDir, scriptsDir string
	cmd := &cobra.Command{
		Use:   "list [filter]",
		Short: "List local PAD test cases and their target flow/subflows",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			filter := ""
			if len(args) > 0 {
				filter = args[0]
			}
			rep, err := svc.ListTests(service.TestListRequest{
				Filter:     filter,
				OutDir:     ov.outDir,
				ResultsDir: resultsDir,
				ScriptsDir: scriptsDir,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if len(rep.Tests) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No PAD test cases found.")
				return err
			}
			tw := tabwriter.NewWriter(opts.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "TEST\tSTATUS\tSOURCE\tREPORTER\tTARGET FLOW\tSUBFLOWS")
			for _, tc := range rep.Tests {
				target := tc.TargetFlowName
				if target == "" {
					target = tc.TargetFlowID
				}
				repFlag := "no"
				if tc.HasReporter {
					repFlag = "yes"
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
					tc.TestName, tc.Status, tc.StatusSource, repFlag, target, strings.Join(tc.TargetSubflows, ", "))
			}
			return tw.Flush()
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().StringVar(&resultsDir, "results-dir", "", "Override local test-results directory")
	cmd.Flags().StringVar(&scriptsDir, "scripts-dir", "", "Override PAD Console\\Scripts directory")
	return cmd
}

func newTestStatusCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var resultsDir, scriptsDir string
	cmd := &cobra.Command{
		Use:   "status [filter]",
		Short: "Show detailed latest status for local PAD test cases",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			filter := ""
			if len(args) > 0 {
				filter = args[0]
			}
			rep, err := svc.ListTests(service.TestListRequest{
				Filter:     filter,
				OutDir:     ov.outDir,
				ResultsDir: resultsDir,
				ScriptsDir: scriptsDir,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, rep)
			}
			if len(rep.Tests) == 0 {
				_, err := fmt.Fprintln(opts.Out, "No PAD test cases found.")
				return err
			}
			for _, tc := range rep.Tests {
				_, _ = fmt.Fprintf(opts.Out, "%-8s %s (%s)\n", strings.ToUpper(tc.Status), tc.TestName, tc.StatusSource)
				if tc.TargetFlowName != "" || tc.TargetFlowID != "" {
					_, _ = fmt.Fprintf(opts.Out, "  target:   %s (%s)\n", tc.TargetFlowName, tc.TargetFlowID)
				}
				if len(tc.TargetSubflows) > 0 {
					_, _ = fmt.Fprintf(opts.Out, "  subflows: %s\n", strings.Join(tc.TargetSubflows, ", "))
				}
				if len(tc.MissingSubflows) > 0 {
					_, _ = fmt.Fprintf(opts.Out, "  MISSING:  %s\n", strings.Join(tc.MissingSubflows, ", "))
				}
				if tc.LatestResult != nil {
					if tc.LatestResult.FailedCase != "" || tc.LatestResult.ErrorMessage != "" {
						_, _ = fmt.Fprintf(opts.Out, "  failure:  [%s] %s\n", tc.LatestResult.FailedCase, tc.LatestResult.ErrorMessage)
					}
					if tc.LatestResult.FilePath != "" {
						_, _ = fmt.Fprintf(opts.Out, "  result:   %s\n", tc.LatestResult.FilePath)
					}
				}
				if tc.LatestRun != nil && tc.LatestRun.ErrorGifPath != "" {
					_, _ = fmt.Fprintf(opts.Out, "  gif:      %s\n", tc.LatestRun.ErrorGifPath)
				}
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().StringVar(&resultsDir, "results-dir", "", "Override local test-results directory")
	cmd.Flags().StringVar(&scriptsDir, "scripts-dir", "", "Override PAD Console\\Scripts directory")
	return cmd
}

func newTestRunCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var resultsDir, scriptsDir string
	var noWait bool
	var timeout, poll time.Duration
	cmd := &cobra.Command{
		Use:   "run <test|flow>",
		Short: "Launch PAD test case(s) via ms-powerautomate:// and wait for local results",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return UsageError(fmt.Errorf("--timeout must be > 0, got %s", timeout))
			}
			if poll <= 0 {
				return UsageError(fmt.Errorf("--poll must be > 0, got %s", poll))
			}
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			rep, err := svc.RunTests(ctx, service.TestRunRequest{
				Target:       args[0],
				OutDir:       ov.outDir,
				ResultsDir:   resultsDir,
				ScriptsDir:   scriptsDir,
				Wait:         !noWait,
				Timeout:      timeout,
				PollInterval: poll,
			})
			if err != nil {
				return DomainError(err)
			}

			if opts.JSON {
				if err := writeJSON(opts.Out, rep); err != nil {
					return DomainError(err)
				}
				if !noWait && !rep.Passed {
					return SilentExitError(ExitError)
				}
				return nil
			}

			for _, r := range rep.Results {
				_, _ = fmt.Fprintf(opts.Out, "%-15s %s (%s, %.2fs)\n",
					strings.ToUpper(r.Status), r.TestName, r.StatusSource, r.DurationSec)
				if r.Result != nil && (r.Result.FailedCase != "" || r.Result.ErrorMessage != "") {
					_, _ = fmt.Fprintf(opts.Out, "  failure: [%s] %s\n", r.Result.FailedCase, r.Result.ErrorMessage)
				}
				if r.Run != nil && r.Run.ErrorGifPath != "" {
					_, _ = fmt.Fprintf(opts.Out, "  gif:     %s\n", r.Run.ErrorGifPath)
				}
				if r.Error != "" {
					_, _ = fmt.Fprintf(opts.Out, "  error:   %s\n", r.Error)
				}
				if r.Hint != "" {
					_, _ = fmt.Fprintf(opts.Out, "  hint:    %s\n", r.Hint)
				}
			}

			if !noWait && !rep.Passed {
				return SilentExitError(ExitError)
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().StringVar(&resultsDir, "results-dir", "", "Override local test-results directory")
	cmd.Flags().StringVar(&scriptsDir, "scripts-dir", "", "Override PAD Console\\Scripts directory")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "Return immediately after launching the test case(s)")
	cmd.Flags().DurationVar(&timeout, "timeout", 90*time.Second, "Maximum time to wait per test case")
	cmd.Flags().DurationVar(&poll, "poll", 500*time.Millisecond, "Polling interval while waiting for results")
	return cmd
}

func newTestScaffoldCmd(opts *Options) *cobra.Command {
	var ov serviceOverrides
	var testName, resultsDir string
	var clip bool
	cmd := &cobra.Command{
		Use:   "scaffold <flow> <subflow>",
		Short: "Generate a paste-ready PAD test case script with local JSON result reporting",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			svc, err := opts.newService(ov)
			if err != nil {
				return DomainError(err)
			}
			res, err := svc.ScaffoldTest(service.TestScaffoldRequest{
				Flow:       args[0],
				Subflow:    args[1],
				TestName:   testName,
				OutDir:     ov.outDir,
				ResultsDir: resultsDir,
				Clip:       clip,
			})
			if err != nil {
				return DomainError(err)
			}
			if opts.JSON {
				return writeJSON(opts.Out, res)
			}
			_, _ = fmt.Fprint(opts.Out, res.Robin)
			if res.Copied {
				_, _ = fmt.Fprintf(opts.Err, "Copied %s to clipboard (check_errors=%d).\n", res.TestName, res.CheckErrors)
			}
			return nil
		},
	}
	addSourceFlags(cmd, &ov)
	cmd.Flags().StringVar(&testName, "name", "", "Name for the generated test case (defaults to TC_<subflow>)")
	cmd.Flags().StringVar(&resultsDir, "results-dir", "", "Override local test-results directory")
	cmd.Flags().BoolVar(&clip, "clip", false, "Copy the generated Robin script to the clipboard")
	return cmd
}
