package scvsdk

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/projanvil/scv/internal/core/supervisor"
)

// Version is the SDK release identity reported by Capabilities.
const Version = "0.1.0"

// PerceiveContract is the frozen perceive.py JSON contract range the SDK
// targets. It matches the engine's handshake constants.
const PerceiveContract = "1.x"

// Client owns the SDK assembly: one WoCA invoker, one SCV supervisor, and
// the resolved scv home layout. Methods are safe for concurrent use.
type Client struct {
	ctx        context.Context
	cfg        Config
	invoker    documentInvoker
	sup        *supervisor.Supervisor
	assetsRoot string
}

// New validates cfg, resolves the scv home layout, builds the WoCA
// invoker, and assembles the SCV supervisor.
//
// The in-memory supervisor config carries a non-nil LLM section so the
// run pipeline opens its generating stage. That section is NOT written to
// config.json: the native scv CLI keeps its structure-only behavior.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg = cfg.withEnv()
	resolved, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	if err := resolved.Validate(); err != nil {
		return nil, err
	}
	inv, err := newDocumentInvoker(resolved)
	if err != nil {
		return nil, err
	}

	scfg := supervisor.Config{
		ScvHome: resolved.ScvHome,
		Path:    ConfigPath(resolved.ScvHome),
		LLM: &supervisor.LLM{
			Mode:     "woca",
			TimeoutS: resolved.TimeoutS,
			Retry:    resolved.Retry,
		},
		StructureLanguages:       append([]string(nil), resolved.Languages...),
		StructureExtensions:      append([]string(nil), resolved.Extensions...),
		StructureAnalysisEnabled: true,
	}
	sup, err := supervisor.New(ctx, scfg)
	if err != nil {
		return nil, fmt.Errorf("scvsdk: assemble supervisor: %w", err)
	}
	assetsRoot := resolved.AssetsRoot
	if assetsRoot == "" {
		assetsRoot = filepath.Join(resolved.ScvHome, "perception", "docgen")
	}
	return &Client{
		ctx:        ctx,
		cfg:        resolved,
		invoker:    inv,
		sup:        sup,
		assetsRoot: assetsRoot,
	}, nil
}

// Config returns a redacted copy of the effective configuration.
func (c *Client) Config() Config { return c.cfg.Redacted() }

// NewReadOnly builds a client for inspection only. It needs no model
// credentials and no supervisor assembly, so status, events, and job
// listing work on a host that has never configured a provider. Run,
// Resume, and Capabilities are unavailable on this client.
func NewReadOnly(scvHome string) *Client {
	return &Client{ctx: context.Background(), cfg: Config{ScvHome: scvHome}}
}

// ScvHome returns the resolved SCV home.
func (c *Client) ScvHome() string { return c.cfg.ScvHome }

// Configure persists cfg into the shared <scv-home>/config.json. The
// caller's Config fields override the file; other keys are preserved.
func (c *Client) Configure(cfg Config) error {
	merged := c.cfg
	if cfg.Provider != "" {
		merged.Provider = cfg.Provider
	}
	if cfg.BaseURL != "" {
		merged.BaseURL = cfg.BaseURL
	}
	if cfg.Model != "" {
		merged.Model = cfg.Model
	}
	if cfg.APIKey != "" {
		merged.APIKey = cfg.APIKey
	}
	if cfg.Lang != "" {
		merged.Lang = cfg.Lang
	}
	if cfg.TimeoutS > 0 {
		merged.TimeoutS = cfg.TimeoutS
	}
	if cfg.Retry != 0 {
		merged.Retry = cfg.Retry
		if merged.Retry < 0 {
			merged.Retry = 0
		}
	}
	if cfg.MaxTokens > 0 {
		merged.MaxTokens = cfg.MaxTokens
	}
	if cfg.Temperature > 0 {
		merged.Temperature = cfg.Temperature
	}
	if len(cfg.Languages) > 0 {
		merged.Languages = append([]string(nil), cfg.Languages...)
	}
	if len(cfg.Extensions) > 0 {
		merged.Extensions = append([]string(nil), cfg.Extensions...)
	}
	if cfg.AssetsRoot != "" {
		merged.AssetsRoot = cfg.AssetsRoot
	}
	if cfg.ScvHome != "" {
		merged.ScvHome = cfg.ScvHome
	}
	if err := SaveConfig(ConfigPath(merged.ScvHome), merged); err != nil {
		return err
	}
	c.cfg = merged
	return nil
}

// RunRequest is one knowledge-base run. Source is a git URL, a local git
// worktree, or a local directory. OutputDir relocates the analysis
// artifacts. Lang defaults to the client's configured language.
type RunRequest struct {
	Source        string
	Project       string
	OutputDir     string
	Lang          string
	SkipUnchanged bool
	AllowDegraded bool
	Force         bool
}

func (r RunRequest) toSupervisor(fallbackLang string) supervisor.RunRequest {
	lang := r.Lang
	if lang == "" {
		lang = fallbackLang
	}
	return supervisor.RunRequest{
		Source:        r.Source,
		Project:       r.Project,
		OutputDir:     r.OutputDir,
		Lang:          lang,
		SkipUnchanged: r.SkipUnchanged,
		AllowDegraded: r.AllowDegraded,
		Force:         r.Force,
	}
}

// Run starts a knowledge-base workflow and returns as soon as the job id
// is stable. Progress is available through Workflow.Status, Events, and
// Progress; Wait blocks for the terminal result.
func (c *Client) Run(ctx context.Context, req RunRequest) (*Workflow, error) {
	return c.start(ctx, req, false, "")
}

// Resume continues an interrupted, failed, or cancelled job.
//
// The engine has no native stage resume, and WoCA Complete has no
// checkpoint. Resume therefore starts a new run with the original source
// and analysis dir (recovered from the job event log) and skips documents
// whose output files already exist. The deterministic structure stage
// re-runs; LLM calls do not repeat.
//
// A job that already ended as done or skipped is returned as a read-only
// snapshot workflow.
func (c *Client) Resume(ctx context.Context, jobID string) (*Workflow, error) {
	snap, events, err := readJob(c.cfg.ScvHome, jobID)
	if err != nil {
		return nil, err
	}
	if IsTerminal(snap.State) && snap.State != StateFailed && snap.State != StateCancelled {
		return c.Open(ctx, jobID)
	}
	source, analysisDir := recoverRunSource(events)
	if source == "" || analysisDir == "" {
		return nil, fmt.Errorf("%w: job %s", ErrResumeMissingSource, jobID)
	}
	req := RunRequest{
		Source:    source,
		OutputDir: analysisDir,
		Lang:      c.cfg.Lang,
		Force:     true,
	}
	w, err := c.start(ctx, req, true, jobID)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// Open attaches to an existing job by id. The returned workflow is
// read-only: Status, Events, and Progress work; Cancel and Wait return
// ErrSnapshotOnly.
func (c *Client) Open(ctx context.Context, jobID string) (*Workflow, error) {
	if _, _, err := readJob(c.cfg.ScvHome, jobID); err != nil {
		return nil, err
	}
	return &Workflow{id: jobID, client: c, snapshotOnly: true}, nil
}

func (c *Client) start(ctx context.Context, req RunRequest, skipExisting bool, resumedFrom string) (*Workflow, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	docs := &knowledgeGenerator{
		invoker:      c.invoker,
		skillMode:    c.cfg.SkillMode,
		assetsRoot:   c.assetsRoot,
		lang:         req.Lang,
		timeout:      time.Duration(c.cfg.TimeoutS) * time.Second,
		retry:        c.cfg.Retry,
		skipExisting: skipExisting,
	}
	if docs.lang == "" {
		docs.lang = c.cfg.Lang
	}
	if docs.skillMode == SkillModeSession && kitLang(docs.lang) != kitLang(c.cfg.Lang) {
		cfg := c.cfg
		cfg.Lang = docs.lang
		cfg.SkillRoot = filepath.Join(c.cfg.ScvHome, "woca-"+kitLang(docs.lang))
		inv, err := newSkillSessionInvoker(cfg)
		if err != nil {
			return nil, err
		}
		docs.invoker = inv
	}
	handle, err := c.sup.RunWithDocs(ctx, req.toSupervisor(c.cfg.Lang), docs)
	if err != nil {
		return nil, fmt.Errorf("scvsdk: start run: %w", err)
	}
	return &Workflow{id: handle.ID, client: c, handle: handle, resumedFrom: resumedFrom}, nil
}

// Capabilities reports the resolved environment, the language registry
// mirror, and which resume forms the SDK supports.
type Capabilities struct {
	SDKVersion       string   `json:"sdk_version"`
	PerceiveContract string   `json:"perceive_contract"`
	ScvHome          string   `json:"scv_home"`
	Provider         string   `json:"provider"`
	BaseURL          string   `json:"base_url"`
	Model            string   `json:"model"`
	APIKeyRef        string   `json:"api_key_ref"`
	WocaProviders    []string `json:"woca_providers"`

	PerceptionRoot string `json:"perception_root"`
	NativeAnalyzer string `json:"native_analyzer,omitempty"`
	AssetsRoot     string `json:"assets_root"`
	AssetsReady    bool   `json:"assets_ready"`

	Languages  LanguageSummary `json:"languages"`
	Extensions []string        `json:"extensions"`

	Uv      bool `json:"uv"`
	Python3 bool `json:"python3"`
	Git     bool `json:"git"`
	Go      bool `json:"go"`

	JobResume   bool `json:"job_resume"`
	BatchResume bool `json:"batch_resume"`
	WocaResume  bool `json:"woca_checkpoint_resume"`

	Notes []string `json:"notes"`
}

// Capabilities discovers the host environment through the supervisor
// facade. A discovery failure is reported in Notes instead of failing the
// call, so diagnostics stay usable on a partially installed host.
func (c *Client) Capabilities(ctx context.Context) (*Capabilities, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cap := &Capabilities{
		SDKVersion:       Version,
		PerceiveContract: PerceiveContract,
		ScvHome:          c.cfg.ScvHome,
		Provider:         c.cfg.Provider,
		BaseURL:          c.cfg.BaseURL,
		Model:            c.cfg.Model,
		WocaProviders:    wocaProviders(),
		PerceptionRoot:   "",
		AssetsRoot:       c.assetsRoot,
		Languages:        summarizeLanguages(c.cfg, ""),
		Extensions:       append([]string(nil), c.cfg.Extensions...),
		JobResume:        true,
		BatchResume:      true,
		WocaResume:       false,
		Notes: []string{
			"WoCA Complete has no checkpoint; resume skips finished documents instead of continuing an LLM call.",
			"Job resume re-runs the deterministic structure stage.",
		},
	}
	if isKeyReference(c.cfg.APIKey) {
		cap.APIKeyRef = c.cfg.APIKey
	} else {
		cap.APIKeyRef = "literal (not persisted)"
	}

	envSnap, err := c.sup.Env(ctx)
	if err != nil {
		cap.Notes = append(cap.Notes, "environment discovery failed: "+err.Error())
	} else {
		cap.PerceptionRoot = envSnap.PerceptionRoot
		cap.NativeAnalyzer = envSnap.NativeAnalyzer
		if cap.NativeAnalyzer != "" {
			cap.Languages.Runtime = cap.NativeAnalyzer
			if registry, _, err := NativeRegistry(ctx, cap.NativeAnalyzer); err == nil {
				cap.Languages.Known, cap.Languages.Unknown = ValidateRegistry(c.cfg.Languages, registry)
			} else {
				cap.Notes = append(cap.Notes, "native registry unavailable: "+err.Error())
			}
			cap.Languages.Note = "The native analyzer performs structure extraction; Python and uv are not required."
		} else {
			cap.Languages.Runtime = "perception/analyzer/structure/langs.py"
			cap.Languages.Note = "AST extraction uses the legacy Python tree-sitter analyzer."
		}
		cap.Notes = append(cap.Notes, cap.Languages.Note)
		cap.Uv = envSnap.Uv != nil
		cap.Python3 = envSnap.Python3 != nil
		cap.Git = envSnap.Git != nil
		cap.Go = envSnap.Go != nil
	}
	cap.AssetsReady = assetsReady(c.assetsRoot, c.cfg.Lang)
	return cap, nil
}

func assetsReady(root, lang string) bool {
	_, err := packedAssets(root, langDir(lang))
	if err == nil {
		return true
	}
	_, ok := checkoutAssets(root, langDir(lang))
	return ok
}

// recoverRunSource rebuilds a run request from the frozen event log.
// Preparing carries repo_path; finalizing and job_result carry
// analysis_dir. Both are needed to resume into the same directory.
func recoverRunSource(events []Event) (source, analysisDir string) {
	for _, ev := range events {
		if ev.Detail == nil {
			continue
		}
		if v, ok := ev.Detail["repo_path"].(string); ok && v != "" && source == "" {
			source = v
		}
		if v, ok := ev.Detail["analysis_dir"].(string); ok && v != "" {
			analysisDir = v
		}
	}
	return source, analysisDir
}

func jobDir(scvHome, id string) string {
	return filepath.Join(scvHome, "jobs", filepath.Base(id))
}

// Batch returns the batch workflow manager bound to this client's home.
func (c *Client) Batch() *BatchManager {
	return NewBatchManager(c.cfg.ScvHome, c)
}

// NewDocGenerator builds the WoCA-backed document generator for the core
// CLI run path. The scv CLI passes it to run.RunWith so a configured
// model produces the four knowledge-base documents without a second
// command or a second binary.
func NewDocGenerator(cfg Config, lang string) (supervisor.DocGenerator, error) {
	if lang != "" {
		cfg.Lang = lang
	}
	resolved, err := cfg.withEnv().withDefaults()
	if err != nil {
		return nil, err
	}
	if err := resolved.Validate(); err != nil {
		return nil, err
	}
	inv, err := newDocumentInvoker(resolved)
	if err != nil {
		return nil, err
	}
	assetsRoot := resolved.AssetsRoot
	if assetsRoot == "" {
		assetsRoot = filepath.Join(resolved.ScvHome, "perception", "docgen")
	}
	if lang == "" {
		lang = resolved.Lang
	}
	return &knowledgeGenerator{
		invoker:    inv,
		skillMode:  resolved.SkillMode,
		assetsRoot: assetsRoot,
		lang:       lang,
		timeout:    time.Duration(resolved.TimeoutS) * time.Second,
		retry:      resolved.Retry,
	}, nil
}
