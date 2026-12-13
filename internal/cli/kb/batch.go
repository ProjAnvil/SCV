package kb

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/core/sdk"
)

func newBatchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "batch",
		Short: "Go workflow for multi-repository knowledge-base generation",
	}
	cmd.AddCommand(
		newBatchPlanCmd(),
		newBatchStatusCmd(),
		newBatchResumeCmd(),
		newBatchRunCmd(),
		newBatchListCmd(),
		newBatchCleanupCmd(),
	)
	return cmd
}

func newBatchPlanCmd() *cobra.Command {
	var configPath, sessionID string
	var batchSize int
	var failFast, parallel bool
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Build a batch session from a shared SCV config.json",
		Long: "Read the repos array of a config file and persist a session under\n" +
			"<scv-home>/sessions/<id>.json. This is the Go equivalent of\n" +
			"batch_manager.py plan.",
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			if configPath == "" {
				configPath, err = resolveConfigPath()
				if err != nil {
					return fail(exitError, err)
				}
			}
			if sessionID == "" {
				sessionID = fmt.Sprintf("b_%d", time.Now().Unix())
			}
			m := &scvsdk.BatchManager{Home: home}
			s, err := m.PlanFromConfig(configPath, sessionID, batchSize, failFast, parallel)
			if err != nil {
				return fail(exitError, err)
			}
			sum, err := m.Status(sessionID)
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"session": s, "summary": sum})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file with a repos array (default <scv-home>/config.json)")
	cmd.Flags().StringVar(&sessionID, "session", "", "session id (default b_<unix timestamp>)")
	cmd.Flags().IntVar(&batchSize, "batch-size", 0, "repos per batch (default config batch_size or 5)")
	cmd.Flags().BoolVar(&failFast, "fail-fast", false, "skip pending repos after the first failure")
	cmd.Flags().BoolVar(&parallel, "parallel", false, "record the parallel hint in the session")
	return cmd
}

func newBatchStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <session-id>",
		Short: "Print a batch session progress summary",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			m := &scvsdk.BatchManager{Home: home}
			sum, err := m.Status(args[0])
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(sum)
		},
	}
}

func newBatchResumeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resume <session-id>",
		Short: "Report what a crashed batch session still has to do",
		Long: "Read-only, matching batch_manager.py resume. Use `scvkb batch run`\n" +
			"to actually continue the pending repos.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			m := &scvsdk.BatchManager{Home: home}
			sum, err := m.Resume(args[0])
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"status": "resumable", "summary": sum})
		},
	}
}

func newBatchRunCmd() *cobra.Command {
	var progress bool
	cmd := &cobra.Command{
		Use:   "run <session-id>",
		Short: "Run every pending repo and stream batch progress as NDJSON",
		Long: "The Go workflow drives plan/next/complete/fail in one process. Each\n" +
			"repo's SCV job progress is forwarded on stdout as one JSON object per\n" +
			"line. Calling run on an existing session resumes its pending repos.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return fail(exitError, err)
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			sum, err := client.Batch().Run(ctx, args[0], func(p scvsdk.BatchProgress) {
				if err := emitJSON(p); err != nil {
					diagf("warning: emit batch progress: %v", err)
				}
				if progress {
					diagf("batch %s: repo=%s %s %d%% (%d/%d)",
						p.SessionID, p.RepoName, p.RepoStatus,
						p.Summary.Percent, p.Summary.Done+p.Summary.Failed+p.Summary.Skipped,
						p.Summary.Total)
				}
			})
			if err != nil {
				return fail(exitError, err)
			}
			diagf("batch %s finished: done=%d failed=%d skipped=%d",
				sum.SessionID, sum.Done, sum.Failed, sum.Skipped)
			if sum.Failed > 0 {
				return fail(exitError, nil)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&progress, "progress", false, "print batch progress to stderr")
	return cmd
}

func newBatchListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List batch sessions",
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			m := &scvsdk.BatchManager{Home: home}
			list, err := m.List()
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"sessions": list, "count": len(list)})
		},
	}
}

func newBatchCleanupCmd() *cobra.Command {
	var days int
	cmd := &cobra.Command{
		Use:   "cleanup",
		Short: "List session files older than N days (never deletes)",
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			m := &scvsdk.BatchManager{Home: home}
			ids, err := m.CleanupCandidates(time.Duration(days) * 24 * time.Hour)
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"candidates": ids, "count": len(ids), "deleted": false})
		},
	}
	cmd.Flags().IntVar(&days, "older-than-days", 30, "minimum session age in days")
	return cmd
}
