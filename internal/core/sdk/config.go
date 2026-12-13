package scvsdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config is the SDK configuration. Provider and Model are mandatory;
// BaseURL selects an OpenAI- or Anthropic-compatible gateway; APIKey
// accepts a literal value, "env:VAR", or "file:/path".
//
// No WoCA type appears in this struct. The SDK maps these fields onto the
// engine internally.
type Config struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url,omitempty"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key,omitempty"`

	ScvHome string `json:"scv_home,omitempty"`
	Lang    string `json:"lang,omitempty"`

	TimeoutS    int     `json:"timeout_s,omitempty"`
	Retry       int     `json:"retry,omitempty"`
	MaxTokens   int     `json:"max_tokens,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`

	Languages  []string `json:"structure_languages,omitempty"`
	Extensions []string `json:"structure_extensions,omitempty"`

	// AssetsRoot overrides the docgen prompt asset directory. Empty means
	// <scv-home>/perception/docgen, with a repository-checkout fallback.
	AssetsRoot string `json:"assets_root,omitempty"`

	// SkillMode selects the model lane: "complete" (default, one bare
	// model call) or "session" (NewSession with the Skill and Read tools).
	SkillMode string `json:"skill_mode,omitempty"`
	// SkillRoot is the woca config root for the session lane. Empty means
	// <scv-home>/woca; woca reads <root>/.woca/skills.
	SkillRoot string `json:"skill_root,omitempty"`
	// SkillSource is the SCV checkout skill directory (skills/<lang>).
	// The session lane symlinks it into the woca config root; it never
	// copies or mirrors the files.
	SkillSource string `json:"skill_source,omitempty"`
	// MaxTurns bounds the session lane's tool rounds.
	MaxTurns int `json:"max_turns,omitempty"`
}

const (
	defaultTimeoutS  = 600
	defaultRetry     = 1
	defaultMaxTokens = 8192
	defaultLang      = "zh"
)

// ConfigEnvPrefix is the prefix of the environment overrides applied by
// withEnv. Explicit CLI flags and Config fields win over the file; env
// wins over file defaults.
const ConfigEnvPrefix = "SCV_WOCA_"

// DefaultHome resolves the SCV home: SCV_HOME, else ~/.scv.
func DefaultHome() (string, error) {
	return defaultScvHome()
}

// defaultScvHome resolves the SCV home: SCV_HOME, else ~/.scv.
func defaultScvHome() (string, error) {
	if v := os.Getenv("SCV_HOME"); v != "" {
		return v, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("scvsdk: resolve home directory: %w", err)
	}
	return filepath.Join(h, ".scv"), nil
}

// withDefaults fills zero-valued fields without overwriting user choices.
func (c Config) withDefaults() (Config, error) {
	out := c
	if out.ScvHome == "" {
		h, err := defaultScvHome()
		if err != nil {
			return Config{}, err
		}
		out.ScvHome = h
	}
	if out.Lang == "" {
		out.Lang = defaultLang
	}
	if out.TimeoutS <= 0 {
		out.TimeoutS = defaultTimeoutS
	}
	if out.Retry == 0 {
		out.Retry = defaultRetry
	} else if out.Retry < 0 {
		out.Retry = 0
	}
	if out.MaxTokens <= 0 {
		out.MaxTokens = defaultMaxTokens
	}
	if len(out.Languages) == 0 {
		out.Languages = append([]string(nil), DefaultLanguages()...)
	}
	if len(out.Extensions) == 0 {
		out.Extensions = append([]string(nil), DefaultExtensions()...)
	}
	if out.SkillMode == "" {
		out.SkillMode = SkillModeComplete
	}
	if out.MaxTurns <= 0 {
		out.MaxTurns = defaultMaxTurns
	}
	return out, nil
}

// withEnv applies SCV_WOCA_* overrides to fields still unset. Callers
// that built Config from flags should pass the flag values as non-empty
// so the env cannot override an explicit choice.
func (c Config) withEnv() Config {
	get := func(name string) string { return os.Getenv(ConfigEnvPrefix + name) }
	if c.Provider == "" {
		c.Provider = get("PROVIDER")
	}
	if c.BaseURL == "" {
		c.BaseURL = get("BASE_URL")
	}
	if c.Model == "" {
		c.Model = get("MODEL")
	}
	if c.APIKey == "" {
		c.APIKey = get("API_KEY")
	}
	if c.Lang == "" {
		c.Lang = get("LANG")
	}
	if c.SkillMode == "" {
		c.SkillMode = get("SKILL_MODE")
	}
	if c.SkillRoot == "" {
		c.SkillRoot = get("SKILL_ROOT")
	}
	if c.SkillSource == "" {
		c.SkillSource = get("SKILL_SOURCE")
	}
	if c.MaxTurns == 0 {
		if v := get("MAX_TURNS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				c.MaxTurns = n
			}
		}
	}
	return c
}

// Validate checks the four model credentials fields. Provider names are
// deliberately not whitelisted: a gateway can ride any label WoCA knows,
// and BuildModel reports unknown providers with a precise error.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Provider) == "" || strings.TrimSpace(c.Model) == "" {
		return ErrConfigIncomplete
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("%w: set api_key, env:%sAPI_KEY, or --api-key-env",
			ErrConfigIncomplete, ConfigEnvPrefix)
	}
	switch strings.TrimSpace(c.SkillMode) {
	case "", SkillModeComplete, SkillModeSession:
	default:
		return fmt.Errorf("scvsdk: unknown skill_mode %q — use %q or %q",
			c.SkillMode, SkillModeComplete, SkillModeSession)
	}
	return nil
}

// resolveAPIKey dereferences an "env:" or "file:" reference. Literal
// values are returned unchanged. The resolved key never enters logs,
// argv, or the event stream.
func (c Config) resolveAPIKey() (string, error) {
	v := strings.TrimSpace(c.APIKey)
	if v == "" {
		return "", fmt.Errorf("%w: empty api_key", ErrAPIKeyUnresolved)
	}
	switch {
	case strings.HasPrefix(v, "env:"):
		name := strings.TrimSpace(strings.TrimPrefix(v, "env:"))
		if name == "" {
			return "", fmt.Errorf("%w: env: reference has no variable name", ErrAPIKeyUnresolved)
		}
		val := os.Getenv(name)
		if val == "" {
			return "", fmt.Errorf("%w: environment variable %s is unset or empty", ErrAPIKeyUnresolved, name)
		}
		return val, nil
	case strings.HasPrefix(v, "file:"):
		path := strings.TrimSpace(strings.TrimPrefix(v, "file:"))
		if path == "" {
			return "", fmt.Errorf("%w: file: reference has no path", ErrAPIKeyUnresolved)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("%w: read %s: %v", ErrAPIKeyUnresolved, path, err)
		}
		val := strings.TrimSpace(string(data))
		if val == "" {
			return "", fmt.Errorf("%w: %s is empty", ErrAPIKeyUnresolved, path)
		}
		return val, nil
	default:
		return v, nil
	}
}

// ConfigPath returns the config file the SDK reads and writes.
func ConfigPath(scvHome string) string {
	return filepath.Join(scvHome, "config.json")
}

// sdkConfigSection is the key under which the model configuration lives
// in the shared config.json. The SCV engine ignores unknown keys.
const modelConfigSection = "model"

// LoadConfig reads the SDK section of config.json and applies defaults.
// A missing file is not an error. Env overrides fill fields the file
// leaves unset.
func LoadConfig(path, scvHome string) (Config, error) {
	cfg := Config{ScvHome: scvHome}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("scvsdk: read config %s: %w", path, err)
		}
	} else {
		var file struct {
			Model      *Config  `json:"model"`
			Legacy     *Config  `json:"scvsdk"`
			Languages  []string `json:"structure_languages"`
			Extensions []string `json:"structure_extensions"`
		}
		if err := json.Unmarshal(data, &file); err != nil {
			return Config{}, fmt.Errorf("scvsdk: parse config %s: %w", path, err)
		}
		src := file.Model
		if src == nil {
			src = file.Legacy
		}
		if src != nil {
			cfg = *src
		}
		cfg.Languages = file.Languages
		cfg.Extensions = file.Extensions
	}
	cfg.ScvHome = scvHome
	cfg = cfg.withEnv()
	return cfg.withDefaults()
}

// SaveConfig persists cfg into the shared config.json, preserving every
// other key (the file is shared with perceive.py and the scv CLI).
//
// A literal API key is never written to config.json: it is stored in
// <scv-home>/.scv_api_key with mode 0600 and replaced by a "file:"
// reference. Explicit env:/file: references are written verbatim.
func SaveConfig(path string, cfg Config) error {
	raw := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("scvsdk: parse existing config %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("scvsdk: read existing config %s: %w", path, err)
	}

	stored := cfg
	stored.ScvHome = ""
	if strings.TrimSpace(stored.APIKey) != "" && !isKeyReference(stored.APIKey) {
		keyPath := filepath.Join(filepath.Dir(path), ".scv_api_key")
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			return fmt.Errorf("scvsdk: prepare key directory: %w", err)
		}
		if err := os.WriteFile(keyPath, []byte(stored.APIKey), 0o600); err != nil {
			return fmt.Errorf("scvsdk: write api key file: %w", err)
		}
		abs, err := filepath.Abs(keyPath)
		if err != nil {
			return fmt.Errorf("scvsdk: resolve api key path: %w", err)
		}
		stored.APIKey = "file:" + abs
	}

	raw[modelConfigSection] = stored
	raw["structure_languages"] = cfg.Languages
	raw["structure_extensions"] = cfg.Extensions

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("scvsdk: prepare config directory: %w", err)
	}
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("scvsdk: marshal config: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config.json.tmp.")
	if err != nil {
		return fmt.Errorf("scvsdk: create config tmp: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("scvsdk: write config tmp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("scvsdk: sync config tmp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("scvsdk: close config tmp: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("scvsdk: swap config into place: %w", err)
	}
	return nil
}

func isKeyReference(v string) bool {
	return strings.HasPrefix(v, "env:") || strings.HasPrefix(v, "file:")
}

// Redacted returns a copy of cfg safe to print: the API key is replaced
// by a fixed marker unless it is already a reference.
func (c Config) Redacted() Config {
	out := c
	if strings.TrimSpace(out.APIKey) != "" && !isKeyReference(out.APIKey) {
		out.APIKey = "***redacted***"
	}
	return out
}
