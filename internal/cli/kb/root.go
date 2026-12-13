package kb

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/cli"
	"github.com/projanvil/scv/internal/core/sdk"
)

const (
	exitOK        = 0
	exitError     = 1
	exitUsage     = 2
	exitCancelled = 10
)

// cliOpts is the shared flag state, set by Commands before flag parsing.
var cliOpts *cli.Options

// exitErr carries a process exit code out of a cobra RunE.
type exitErr struct {
	code int
	err  error
}

func (e *exitErr) Error() string { return e.err.Error() }
func (e *exitErr) Unwrap() error { return e.err }

func fail(code int, err error) error { return &exitErr{code: code, err: err} }

// ExitCode reports the code carried by an exitErr.
func ExitCode(err error) (int, bool) {
	var ee *exitErr
	if errors.As(err, &ee) {
		return ee.code, true
	}
	return 0, false
}

// Commands returns the knowledge-base command set. Commands that collide
// with the core set (run, jobs, env, version) stay internal to this
// package: `scv run` owns the pipeline, `scv serve` owns the HTTP surface.
func Commands(o *cli.Options) []*cobra.Command {
	cliOpts = o
	return []*cobra.Command{
		newConfigCmd(),
		newStatusCmd(),
		newEventsCmd(),
		newCancelCmd(),
		newResumeCmd(),
		newBatchCmd(),
		newLanguagesCmd(),
	}
}

// resolveHome returns the effective SCV home.
func resolveHome() (string, error) {
	if cliOpts.ScvHome != "" {
		return cliOpts.ScvHome, nil
	}
	return scvsdk.DefaultHome()
}

// resolveConfigPath returns the config file path.
func resolveConfigPath() (string, error) {
	if cliOpts.Config != "" {
		return cliOpts.Config, nil
	}
	home, err := resolveHome()
	if err != nil {
		return "", err
	}
	return scvsdk.ConfigPath(home), nil
}

// overlayConfig applies CLI flags to a config loaded from disk. An
// explicit flag always wins over the file and the environment.
func overlayConfig(cfg scvsdk.Config) scvsdk.Config {
	return overlayConfigWith(cfg, cliOpts)
}

func overlayConfigWith(cfg scvsdk.Config, o *cli.Options) scvsdk.Config {
	if o.Provider != "" {
		cfg.Provider = o.Provider
	}
	if o.BaseURL != "" {
		cfg.BaseURL = o.BaseURL
	}
	if o.Model != "" {
		cfg.Model = o.Model
	}
	if o.APIKeyEnv != "" {
		cfg.APIKey = "env:" + o.APIKeyEnv
	} else if o.APIKey != "" {
		cfg.APIKey = o.APIKey
	}
	if o.Lang != "" {
		cfg.Lang = o.Lang
	}
	if o.TimeoutS > 0 {
		cfg.TimeoutS = o.TimeoutS
	}
	if o.Retry >= 0 {
		cfg.Retry = o.Retry
	}
	if o.MaxTokens > 0 {
		cfg.MaxTokens = o.MaxTokens
	}
	if len(o.Languages) > 0 {
		cfg.Languages = splitCSV(o.Languages)
	}
	if len(o.Extensions) > 0 {
		cfg.Extensions = splitCSV(o.Extensions)
	}
	if o.AssetsRoot != "" {
		cfg.AssetsRoot = o.AssetsRoot
	}
	if o.SkillMode != "" {
		cfg.SkillMode = o.SkillMode
	}
	if o.SkillRoot != "" {
		cfg.SkillRoot = o.SkillRoot
	}
	if o.SkillSource != "" {
		cfg.SkillSource = o.SkillSource
	}
	if o.MaxTurns > 0 {
		cfg.MaxTurns = o.MaxTurns
	}
	return cfg
}

func loadConfig() (scvsdk.Config, error) {
	home, err := resolveHome()
	if err != nil {
		return scvsdk.Config{}, err
	}
	path, err := resolveConfigPath()
	if err != nil {
		return scvsdk.Config{}, err
	}
	cfg, err := scvsdk.LoadConfig(path, home)
	if err != nil {
		return scvsdk.Config{}, err
	}
	return overlayConfig(cfg), nil
}

// Config resolves the effective knowledge-base config from the shared
// CLI flags. The scv serve command uses it to build a client per request
// without mutating package-level flag state.
func Config(o *cli.Options) (scvsdk.Config, error) {
	home, err := resolveHomeWith(o)
	if err != nil {
		return scvsdk.Config{}, err
	}
	path, err := resolveConfigPathWith(o)
	if err != nil {
		return scvsdk.Config{}, err
	}
	cfg, err := scvsdk.LoadConfig(path, home)
	if err != nil {
		return scvsdk.Config{}, err
	}
	return overlayConfigWith(cfg, o), nil
}

func resolveHomeWith(o *cli.Options) (string, error) {
	if o.ScvHome != "" {
		return o.ScvHome, nil
	}
	return scvsdk.DefaultHome()
}

func resolveConfigPathWith(o *cli.Options) (string, error) {
	if o.Config != "" {
		return o.Config, nil
	}
	home, err := resolveHomeWith(o)
	if err != nil {
		return "", err
	}
	return scvsdk.ConfigPath(home), nil
}

func newClient() (*scvsdk.Client, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return scvsdk.New(nil, cfg)
}

func emitJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode output: %w", err)
	}
	_, err = fmt.Fprintln(os.Stdout, string(data))
	return err
}

func diagf(format string, args ...any) {
	if !cliOpts.Quiet {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

func splitCSV(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func exitCodeForState(state string) int {
	switch state {
	case scvsdk.StateDone, scvsdk.StateSkipped, "":
		return exitOK
	case scvsdk.StateCancelled:
		return exitCancelled
	default:
		return exitError
	}
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
