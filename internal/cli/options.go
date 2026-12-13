// Package cli holds the shared flag state for the scv command tree.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
)

// Options carries the global flags shared by the core and knowledge-base
// command sets. The scv root command binds every flag to one Options value,
// then passes that value to both command sets before flag parsing.
type Options struct {
	ScvHome string
	Config  string
	EnvFile string
	JSONOut bool
	Quiet   bool

	Provider    string
	BaseURL     string
	Model       string
	APIKey      string
	APIKeyEnv   string
	Lang        string
	TimeoutS    int
	Retry       int
	MaxTokens   int
	Languages   []string
	Extensions  []string
	AssetsRoot  string
	SkillMode   string
	SkillRoot   string
	SkillSource string
	MaxTurns    int
}

// Home resolves the scv home: --scv-home, then $SCV_HOME, then ~/.scv.
func (o *Options) Home() (string, error) {
	if o.ScvHome != "" {
		return o.ScvHome, nil
	}
	if v := os.Getenv("SCV_HOME"); v != "" {
		return v, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(userHome, ".scv"), nil
}

// ConfigPath resolves the config file: --config, else <scv-home>/config.json.
func (o *Options) ConfigPath() (string, error) {
	if o.Config != "" {
		return o.Config, nil
	}
	home, err := o.Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "config.json"), nil
}
