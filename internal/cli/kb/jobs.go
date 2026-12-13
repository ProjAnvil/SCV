package kb

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/core/config"
	"github.com/projanvil/scv/internal/core/env"
	"github.com/projanvil/scv/internal/core/sdk"
)

func newStatusCmd() *cobra.Command {
	var showProgress bool
	cmd := &cobra.Command{
		Use:   "status <job-id>",
		Short: "Read the durable status of a job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			client := scvsdk.NewReadOnly(home)
			w, err := client.Open(context.Background(), args[0])
			if err != nil {
				return fail(exitError, err)
			}
			st, err := w.Status(context.Background())
			if err != nil {
				return fail(exitError, err)
			}
			if !showProgress {
				return emitJSON(st)
			}
			p, err := w.Progress(context.Background())
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(p)
		},
	}
	cmd.Flags().BoolVar(&showProgress, "progress", false, "emit the aggregated Progress instead of the raw Status")
	return cmd
}

func newEventsCmd() *cobra.Command {
	var since int
	var follow bool
	cmd := &cobra.Command{
		Use:   "events <job-id>",
		Short: "Replay or follow a job's NDJSON event log",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			client := scvsdk.NewReadOnly(home)
			w, err := client.Open(context.Background(), args[0])
			if err != nil {
				return fail(exitError, err)
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			cursor := since
			for {
				evs, err := w.Events(ctx, cursor)
				if err != nil {
					return fail(exitError, err)
				}
				for _, ev := range evs {
					if err := emitJSON(ev); err != nil {
						return fail(exitError, err)
					}
					if ev.Seq > cursor {
						cursor = ev.Seq
					}
				}
				if !follow {
					return nil
				}
				st, err := w.Status(ctx)
				if err != nil {
					return fail(exitError, err)
				}
				if scvsdk.IsTerminal(st.State) {
					return nil
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(300 * time.Millisecond):
				}
			}
		},
	}
	cmd.Flags().IntVar(&since, "since", 0, "only emit events with seq greater than N")
	cmd.Flags().BoolVar(&follow, "follow", false, "keep polling until the job reaches a terminal state")
	return cmd
}

func newCancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <job-id>",
		Short: "Signal the process group that owns a live job",
		Long: "A cancel from a different process cannot use the in-process handle, so this\n" +
			"signals the job's owning process group recorded in job.json, matching the\n" +
			"engine's `scv jobs cancel` behavior.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			state, err := scvsdk.CancelJob(home, args[0])
			if err != nil {
				if errors.Is(err, scvsdk.ErrJobNotCancellable) {
					return fail(exitError, err)
				}
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"status": "cancelled", "job_id": args[0], "state": state})
		},
	}
}

func newJobsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "jobs", Short: "Inspect job records"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List recent job snapshots",
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := resolveHome()
			if err != nil {
				return fail(exitError, err)
			}
			jobs, err := scvsdk.ListJobs(home)
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"jobs": jobs, "count": len(jobs)})
		},
	})
	return cmd
}

func newLanguagesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "languages",
		Short: "List the AST language and extension registry mirror",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fail(exitError, err)
			}
			registry, extensions := scvsdk.Languages(), scvsdk.Extensions()
			note := "AST extraction runs in perception/analyzer (tree-sitter); the SDK passes config keys only"
			snap, err := env.Discover(env.Options{ScvHome: cfg.ScvHome})
			if err != nil {
				return fail(exitError, err)
			}
			if snap.NativeAnalyzer != "" {
				registry, extensions, err = scvsdk.NativeRegistry(cmd.Context(), snap.NativeAnalyzer)
				if err != nil {
					return fail(exitError, err)
				}
				note = "Native Go Tree-sitter analyzer"
				path, err := resolveConfigPath()
				if err != nil {
					return fail(exitError, err)
				}
				runCfg, err := config.Load(path, cfg.ScvHome)
				if err != nil {
					return fail(exitError, err)
				}
				if runCfg.UseRuntimeLanguages && cliOpts.Languages == nil {
					cfg.Languages = nil
					for _, l := range registry {
						cfg.Languages = append(cfg.Languages, l.Name)
					}
				}
			}
			known, unknown := scvsdk.ValidateRegistry(cfg.Languages, registry)
			return emitJSON(map[string]any{
				"languages":  registry,
				"extensions": extensions,
				"configured": cfg.Languages,
				"known":      known,
				"unknown":    unknown,
				"note":       note,
			})
		},
	}
}

func newEnvCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "env",
		Short: "Report capabilities and host environment",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return fail(exitError, err)
			}
			cap, err := client.Capabilities(context.Background())
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(cap)
		},
	}
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print SDK and contract versions",
		RunE: func(cmd *cobra.Command, args []string) error {
			return emitJSON(map[string]string{
				"sdk":               scvsdk.Version,
				"perceive_contract": scvsdk.PerceiveContract,
				"binary":            "scvkb",
			})
		},
	}
}
