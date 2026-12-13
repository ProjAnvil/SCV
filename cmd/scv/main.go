package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/cli"
	"github.com/projanvil/scv/internal/cli/engine"
	"github.com/projanvil/scv/internal/cli/kb"
)

// engineVersion is the engine identity reported by `scv --version`.
// pack.sh stamps it with -X main.engineVersion=<ver>.
var engineVersion = "dev"

// newRootCmd assembles the single scv command tree. The core command set
// and the knowledge-base command set share one Options value so flags
// bind once and both sets read the same parsed state.
func newRootCmd(o *cli.Options) *cobra.Command {
	root := &cobra.Command{
		Use:           "scv",
		Short:         "SCV — analysis pipeline, knowledge-base generation, and HTTP service",
		Version:       enginecli.VersionJSON(engineVersion),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			path, explicit := resolveEnvFile(o.EnvFile)
			if path == "" {
				return nil
			}
			if _, err := os.Stat(path); err != nil {
				if explicit {
					return fmt.Errorf("read env file %s: %w", path, err)
				}
				return nil
			}
			n, err := loadDotEnv(path)
			if err != nil {
				return fmt.Errorf("read env file %s: %w", path, err)
			}
			if !o.Quiet && n > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "scv: loaded %d values from %s\n", n, path)
			}
			return nil
		},
	}
	root.SetVersionTemplate(enginecli.VersionJSON(engineVersion) + "\n")

	f := root.PersistentFlags()
	f.StringVar(&o.ScvHome, "scv-home", "", "scv home directory (default $SCV_HOME, else ~/.scv)")
	f.StringVar(&o.Config, "config", "", "config file (default <scv-home>/config.json)")
	f.StringVar(&o.EnvFile, "env-file", "", "dotenv file (default $SCV_ENV_FILE, else nearest .env)")
	f.BoolVar(&o.JSONOut, "json", false, "machine-readable JSON output for the synchronous verbs")
	f.BoolVar(&o.Quiet, "quiet", false, "suppress human diagnostics on stderr")
	f.StringVar(&o.Provider, "provider", "", "model provider")
	f.StringVar(&o.BaseURL, "base-url", "", "provider base URL")
	f.StringVar(&o.Model, "model", "", "model name")
	f.StringVar(&o.APIKey, "api-key", "", "API key (prefer --api-key-env to keep it out of argv)")
	f.StringVar(&o.APIKeyEnv, "api-key-env", "", "read the API key from this environment variable")
	f.StringVar(&o.Lang, "lang", "", "document language (zh or en)")
	f.IntVar(&o.TimeoutS, "timeout", 0, "per-document timeout in seconds")
	f.IntVar(&o.Retry, "retry", -1, "additional attempts per document")
	f.IntVar(&o.MaxTokens, "max-tokens", 0, "max output tokens per model call")
	f.StringSliceVar(&o.Languages, "languages", nil, "structure languages (comma separated)")
	f.StringSliceVar(&o.Extensions, "extensions", nil, "structure extensions (comma separated)")
	f.StringVar(&o.AssetsRoot, "assets-root", "", "docgen prompt asset directory")
	f.StringVar(&o.SkillMode, "skill-mode", "", "model lane: complete (default) or session")
	f.StringVar(&o.SkillRoot, "skill-root", "", "woca config root for the session lane")
	f.StringVar(&o.SkillSource, "skill-source", "", "SCV skills/<lang> directory to link into the config root")
	f.IntVar(&o.MaxTurns, "max-turns", 0, "tool-round cap for the session lane")

	root.AddCommand(enginecli.Commands(o)...)
	root.AddCommand(kb.Commands(o)...)
	root.AddCommand(newServeCmd(o))
	root.AddCommand(newKitCmd(o))
	return root
}

func main() {
	o := &cli.Options{}
	err := newRootCmd(o).Execute()
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "scv:", err)
	if code, ok := enginecli.ExitCode(err); ok {
		os.Exit(code)
	}
	if code, ok := kb.ExitCode(err); ok {
		os.Exit(code)
	}
	os.Exit(2)
}
