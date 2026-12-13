package kb

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/core/sdk"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "model",
		Short: "Read and write the WoCA model configuration",
	}
	cmd.AddCommand(newConfigSetCmd(), newConfigShowCmd(), newConfigPathCmd(), newConfigTestCmd())
	return cmd
}

func newConfigSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set",
		Short: "Persist provider, base URL, model, and API key",
		Long: "Write the model section of <scv-home>/config.json. A literal API key is stored\n" +
			"in <scv-home>/.scv_api_key (mode 0600) and replaced by a file: reference.\n" +
			"Use --api-key-env to store an env: reference instead.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fail(exitError, err)
			}
			path, err := resolveConfigPath()
			if err != nil {
				return fail(exitError, err)
			}
			if err := scvsdk.SaveConfig(path, cfg); err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{
				"status":     "saved",
				"config":     path,
				"model":      cfg.Redacted(),
				"key_policy": "literal keys are written to .scv_api_key (0600); config stores a file: reference",
			})
		},
	}
}

func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the effective configuration with the API key redacted",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fail(exitError, err)
			}
			path, err := resolveConfigPath()
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{
				"config": path,
				"model":  cfg.Redacted(),
			})
		},
	}
}

func newConfigPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print the config file path",
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := resolveConfigPath()
			if err != nil {
				return fail(exitError, err)
			}
			fmt.Println(path)
			return nil
		},
	}
}

func newConfigTestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test",
		Short: "Run one small model call to verify the stored configuration",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fail(exitError, err)
			}
			if err := cfg.Validate(); err != nil {
				return fail(exitError, err)
			}
			out, err := scvsdk.TestModel(cmd.Context(), cfg)
			if err != nil {
				return fail(exitError, err)
			}
			return emitJSON(map[string]any{"status": "ok", "reply": out})
		},
	}
}
