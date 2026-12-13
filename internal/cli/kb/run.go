package kb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/core/sdk"
)

type runFlags struct {
	project       string
	outputDir     string
	lang          string
	resume        string
	progress      bool
	skipUnchanged bool
	force         bool
	allowDegraded bool
}

func newRunCmd() *cobra.Command {
	var f runFlags
	cmd := &cobra.Command{
		Use:   "run <source>",
		Short: "Generate the four SCV knowledge-base documents for a source",
		Long: "Run the SCV pipeline over a git URL, a local git worktree, or a local\n" +
			"directory. stdout is the frozen NDJSON job event stream; human progress\n" +
			"goes to stderr with --progress. Exit codes: 0 done/skipped, 1 failed,\n" +
			"10 cancelled.",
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
			var w *scvsdk.Workflow
			if f.resume != "" {
				w, err = client.Resume(ctx, f.resume)
			} else {
				w, err = client.Run(ctx, scvsdk.RunRequest{
					Source:        args[0],
					Project:       f.project,
					OutputDir:     f.outputDir,
					Lang:          f.lang,
					SkipUnchanged: f.skipUnchanged,
					Force:         f.force,
					AllowDegraded: f.allowDegraded,
				})
			}
			if err != nil {
				return fail(exitError, err)
			}
			diagf("job %s started (resumed_from=%q)", w.JobID(), w.ResumedFrom())
			code, err := streamWorkflow(ctx, w, f.progress)
			if err != nil {
				return fail(code, err)
			}
			return fail(code, nil)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&f.project, "project", "", "project name (overrides the analysis dir name)")
	flags.StringVar(&f.outputDir, "output-dir", "", "analysis artifact directory")
	flags.StringVar(&f.lang, "run-lang", "", "document language for this run")
	flags.StringVar(&f.resume, "resume", "", "resume this job id instead of starting fresh")
	flags.BoolVar(&f.progress, "progress", false, "print stage and document progress to stderr")
	flags.BoolVar(&f.skipUnchanged, "skip-unchanged", false, "skip when the analyzed commit and artifacts are unchanged")
	flags.BoolVar(&f.force, "force", false, "bypass the skip check")
	flags.BoolVar(&f.allowDegraded, "allow-degraded", false, "proceed structure-degraded when uv is missing")
	return cmd
}

func newResumeCmd() *cobra.Command {
	var progress bool
	cmd := &cobra.Command{
		Use:   "resume <job-id>",
		Short: "Continue a failed, cancelled, or interrupted job",
		Long: "Recover source and analysis dir from the job event log, start a new run,\n" +
			"and skip documents whose output files already exist. The deterministic\n" +
			"structure stage re-runs; LLM calls do not repeat.",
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
			w, err := client.Resume(ctx, args[0])
			if err != nil {
				return fail(exitError, err)
			}
			if !w.IsLive() {
				st, err := w.Status(ctx)
				if err != nil {
					return fail(exitError, err)
				}
				diagf("job %s already ended as %s; nothing to resume", args[0], st.State)
				return emitJSON(st)
			}
			diagf("job %s resumed from %s", w.JobID(), w.ResumedFrom())
			code, err := streamWorkflow(ctx, w, progress)
			if err != nil {
				return fail(code, err)
			}
			return fail(code, nil)
		},
	}
	cmd.Flags().BoolVar(&progress, "progress", false, "print stage and document progress to stderr")
	return cmd
}

type waitOutcome struct {
	res *scvsdk.Result
	err error
}

// streamWorkflow prints the frozen NDJSON event stream while the run is in
// flight and returns the process exit code. It never prints non-contract
// objects to stdout.
func streamWorkflow(ctx context.Context, w *scvsdk.Workflow, showProgress bool) (int, error) {
	done := make(chan waitOutcome, 1)
	go func() {
		res, err := w.Wait(ctx)
		done <- waitOutcome{res: res, err: err}
	}()

	since := 0
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case o := <-done:
			var err error
			since, err = drainEvents(ctx, w, since)
			if err != nil {
				diagf("warning: drain events: %v", err)
			}
			p, perr := w.Progress(context.Background())
			if perr == nil {
				if showProgress {
					diagf("%s", p.String())
				}
				diagf("final: state=%s stage=%s docs=%d/%d error=%s",
					p.State, p.Stage, p.DoneDocs, p.TotalDocs, errorText(p.Error))
			}
			if o.err != nil {
				if errors.Is(o.err, context.Canceled) {
					return exitCancelled, nil
				}
				return exitError, o.err
			}
			state := scvsdk.StateDone
			if o.res != nil {
				state = o.res.State
			}
			return exitCodeForState(state), nil
		case <-ticker.C:
			var err error
			since, err = drainEvents(ctx, w, since)
			if err != nil {
				continue
			}
			if showProgress {
				p, perr := w.Progress(ctx)
				if perr == nil {
					diagf("%s", p.String())
				}
			}
		}
	}
}

func drainEvents(ctx context.Context, w *scvsdk.Workflow, since int) (int, error) {
	evs, err := w.Events(ctx, since)
	if err != nil {
		return since, err
	}
	for _, ev := range evs {
		if err := emitJSON(ev); err != nil {
			return since, err
		}
		if ev.Seq > since {
			since = ev.Seq
		}
	}
	return since, nil
}

func errorText(e *scvsdk.EventError) string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}
