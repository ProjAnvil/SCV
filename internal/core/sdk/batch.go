package scvsdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Batch state values. They mirror skills/scripts/batch_manager.py so a
// Go-started batch can be inspected by the Python tooling and vice versa.
const (
	BatchStatusPlanned   = "planned"
	BatchStatusRunning   = "running"
	BatchStatusDone      = "done"
	BatchStatusFailed    = "failed"
	RepoStatusPending    = "pending"
	RepoStatusRunning    = "running"
	RepoStatusDone       = "done"
	RepoStatusFailed     = "failed"
	RepoStatusSkipped    = "skipped"
	BatchStatePending    = "pending"
	BatchStateInProgress = "in_progress"
	BatchStateDone       = "done"
	BatchStateSkipped    = "skipped"
)

// BatchRepo is one repository inside a batch session.
type BatchRepo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	AnalysisDir string `json:"analysis_dir,omitempty"`
	JobID       string `json:"job_id,omitempty"`
}

// Batch is one slice of repos, processed together.
type Batch struct {
	Num     int      `json:"batch_num"`
	RepoIDs []string `json:"repo_ids"`
	Status  string   `json:"status"`
}

// BatchSession is the durable state of one batch run, stored at
// <scv-home>/sessions/<session_id>.json.
type BatchSession struct {
	SessionID       string      `json:"session_id"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
	Status          string      `json:"status"`
	BatchSize       int         `json:"batch_size"`
	FailFast        bool        `json:"fail_fast"`
	Parallel        bool        `json:"parallel"`
	Repos           []BatchRepo `json:"repos"`
	Batches         []Batch     `json:"batches"`
	CurrentBatchNum int         `json:"current_batch_num"`
}

// BatchSummary is the progress view of a batch session.
type BatchSummary struct {
	SessionID       string    `json:"session_id"`
	Status          string    `json:"status"`
	CurrentBatchNum int       `json:"current_batch_num"`
	TotalBatches    int       `json:"total_batches"`
	BatchSize       int       `json:"batch_size"`
	Total           int       `json:"total"`
	Done            int       `json:"done"`
	Failed          int       `json:"failed"`
	Skipped         int       `json:"skipped"`
	Pending         int       `json:"pending"`
	Running         int       `json:"running"`
	Percent         int       `json:"percent"`
	UpdatedAt       time.Time `json:"updated_at"`
	StateFile       string    `json:"state_file"`
}

// RepoSpec is one repository entry of the shared SCV config.json.
type RepoSpec struct {
	Type        string `json:"type"`
	URL         string `json:"url"`
	Path        string `json:"path"`
	ProjectName string `json:"project_name"`
	Branch      string `json:"branch"`
}

// BatchPlan is the input of BatchManager.Plan.
type BatchPlan struct {
	SessionID string
	Repos     []RepoSpec
	BatchSize int
	FailFast  bool
	Parallel  bool
}

// BatchManager owns the Go version of the Python batch state machine.
// It is safe for concurrent use within one process.
type BatchManager struct {
	// Home is the SCV home that owns the sessions directory. Exported so
	// a caller can inspect a batch without constructing a Client.
	Home   string
	client *Client
	mu     sync.Mutex
}

// NewBatchManager builds a manager. client may be nil for inspection;
// Run requires a non-nil client.
func NewBatchManager(home string, client *Client) *BatchManager {
	return &BatchManager{Home: home, client: client}
}

func (m *BatchManager) sessionsDir() string {
	return filepath.Join(m.Home, "sessions")
}

func (m *BatchManager) sessionPath(id string) string {
	return filepath.Join(m.sessionsDir(), filepath.Base(id)+".json")
}

// Load reads a batch session.
func (m *BatchManager) Load(id string) (*BatchSession, error) {
	data, err := os.ReadFile(m.sessionPath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrSessionNotFound, id)
		}
		return nil, fmt.Errorf("scvsdk: read session %s: %w", id, err)
	}
	var s BatchSession
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("scvsdk: parse session %s: %w", id, err)
	}
	return &s, nil
}

// Save atomically writes a batch session.
func (m *BatchManager) Save(s *BatchSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saveLocked(s)
}

func (m *BatchManager) saveLocked(s *BatchSession) error {
	if err := os.MkdirAll(m.sessionsDir(), 0o755); err != nil {
		return fmt.Errorf("scvsdk: prepare sessions dir: %w", err)
	}
	s.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("scvsdk: marshal session: %w", err)
	}
	tmp, err := os.CreateTemp(m.sessionsDir(), ".session.tmp.")
	if err != nil {
		return fmt.Errorf("scvsdk: create session tmp: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("scvsdk: write session tmp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("scvsdk: close session tmp: %w", err)
	}
	if err := os.Rename(name, m.sessionPath(s.SessionID)); err != nil {
		return fmt.Errorf("scvsdk: swap session into place: %w", err)
	}
	return nil
}

// Plan builds a batch session from repo specs and persists it.
func (m *BatchManager) Plan(p BatchPlan) (*BatchSession, error) {
	if strings.TrimSpace(p.SessionID) == "" {
		return nil, errors.New("scvsdk: batch plan needs a session id")
	}
	if len(p.Repos) == 0 {
		return nil, errors.New("scvsdk: batch plan needs at least one repo")
	}
	size := p.BatchSize
	if size <= 0 {
		size = 5
	}
	now := time.Now().UTC()
	s := &BatchSession{
		SessionID: p.SessionID,
		CreatedAt: now,
		Status:    BatchStatusPlanned,
		BatchSize: size,
		FailFast:  p.FailFast,
		Parallel:  p.Parallel,
	}
	for i, r := range p.Repos {
		source := strings.TrimSpace(r.URL)
		if source == "" {
			source = expandHome(strings.TrimSpace(r.Path))
		}
		if source == "" {
			return nil, fmt.Errorf("scvsdk: repo %d has neither url nor path", i)
		}
		name := strings.TrimSpace(r.ProjectName)
		if name == "" {
			name = nameFromSource(source)
		}
		s.Repos = append(s.Repos, BatchRepo{
			ID:     fmt.Sprintf("r%03d", i+1),
			Name:   name,
			Source: source,
			Status: RepoStatusPending,
		})
	}
	var pending []string
	for _, r := range s.Repos {
		pending = append(pending, r.ID)
	}
	for i := 0; i < len(pending); i += size {
		end := i + size
		if end > len(pending) {
			end = len(pending)
		}
		s.Batches = append(s.Batches, Batch{
			Num:     len(s.Batches) + 1,
			RepoIDs: append([]string(nil), pending[i:end]...),
			Status:  BatchStatePending,
		})
	}
	if err := m.Save(s); err != nil {
		return nil, err
	}
	return s, nil
}

// PlanFromConfig reads the repos array of a shared SCV config.json and
// builds a session from it.
func (m *BatchManager) PlanFromConfig(configPath, sessionID string, batchSize int, failFast, parallel bool) (*BatchSession, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("scvsdk: read batch config %s: %w", configPath, err)
	}
	var cfg struct {
		Repos     []RepoSpec `json:"repos"`
		BatchSize int        `json:"batch_size"`
		FailFast  bool       `json:"fail_fast"`
		Parallel  bool       `json:"parallel"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("scvsdk: parse batch config %s: %w", configPath, err)
	}
	if batchSize <= 0 {
		batchSize = cfg.BatchSize
	}
	return m.Plan(BatchPlan{
		SessionID: sessionID,
		Repos:     cfg.Repos,
		BatchSize: batchSize,
		FailFast:  failFast || cfg.FailFast,
		Parallel:  parallel || cfg.Parallel,
	})
}

// Next returns the repos of the current in-progress batch, or promotes the
// next pending batch. An empty repo list means no more work.
func (m *BatchManager) Next(id string) (*BatchSession, []BatchRepo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.loadLocked(id)
	if err != nil {
		return nil, nil, err
	}
	batch := findBatch(s, BatchStateInProgress)
	if batch == nil {
		batch = findBatch(s, BatchStatePending)
		if batch == nil {
			return s, nil, nil
		}
		batch.Status = BatchStateInProgress
		s.CurrentBatchNum = batch.Num
		s.Status = BatchStatusRunning
	}
	byID := repoIndex(s)
	out := make([]BatchRepo, 0, len(batch.RepoIDs))
	for _, rid := range batch.RepoIDs {
		if r := byID[rid]; r != nil && r.Status == RepoStatusPending {
			out = append(out, *r)
		}
	}
	if err := m.saveLocked(s); err != nil {
		return nil, nil, err
	}
	return s, out, nil
}

// Complete marks one repo done and closes the batch when all its repos
// settled.
func (m *BatchManager) Complete(id, repoID, analysisDir, jobID string) (*BatchSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.loadLocked(id)
	if err != nil {
		return nil, err
	}
	r := findRepo(s, repoID)
	if r == nil {
		return nil, fmt.Errorf("scvsdk: repo %s not in session %s", repoID, id)
	}
	r.Status = RepoStatusDone
	r.Error = ""
	r.AnalysisDir = analysisDir
	r.JobID = jobID
	m.closeBatchIfSettled(s)
	m.refreshStatus(s)
	if err := m.saveLocked(s); err != nil {
		return nil, err
	}
	return s, nil
}

// Fail marks one repo failed. With FailFast, every still-pending repo and
// batch is marked skipped.
func (m *BatchManager) Fail(id, repoID, message string) (*BatchSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.loadLocked(id)
	if err != nil {
		return nil, err
	}
	r := findRepo(s, repoID)
	if r == nil {
		return nil, fmt.Errorf("scvsdk: repo %s not in session %s", repoID, id)
	}
	r.Status = RepoStatusFailed
	r.Error = message
	if s.FailFast {
		for i := range s.Repos {
			if s.Repos[i].Status == RepoStatusPending {
				s.Repos[i].Status = RepoStatusSkipped
			}
		}
		for i := range s.Batches {
			if s.Batches[i].Status == BatchStatePending || s.Batches[i].Status == BatchStateInProgress {
				if s.Batches[i].Num != s.CurrentBatchNum {
					s.Batches[i].Status = BatchStateSkipped
				}
			}
		}
	}
	m.closeBatchIfSettled(s)
	m.refreshStatus(s)
	if err := m.saveLocked(s); err != nil {
		return nil, err
	}
	return s, nil
}

// MarkRunning marks one repo running (used by BatchRun).
func (m *BatchManager) MarkRunning(id, repoID string) (*BatchSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.loadLocked(id)
	if err != nil {
		return nil, err
	}
	if r := findRepo(s, repoID); r != nil {
		r.Status = RepoStatusRunning
	}
	if err := m.saveLocked(s); err != nil {
		return nil, err
	}
	return s, nil
}

// Status returns the progress summary of a session.
func (m *BatchManager) Status(id string) (*BatchSummary, error) {
	s, err := m.Load(id)
	if err != nil {
		return nil, err
	}
	return summarizeBatch(m, s), nil
}

// Resume reports what a crashed session still has to do. It is read-only,
// matching batch_manager.py resume. BatchRun performs the continuation.
func (m *BatchManager) Resume(id string) (*BatchSummary, error) {
	return m.Status(id)
}

// Done reports whether every repo settled and no batch is in progress.
func (m *BatchManager) Done(id string) (bool, error) {
	s, err := m.Load(id)
	if err != nil {
		return false, err
	}
	for _, r := range s.Repos {
		if r.Status == RepoStatusPending || r.Status == RepoStatusRunning {
			return false, nil
		}
	}
	for _, b := range s.Batches {
		if b.Status == BatchStateInProgress || b.Status == BatchStatePending {
			return false, nil
		}
	}
	return true, nil
}

// List returns summaries of all sessions, newest first.
func (m *BatchManager) List() ([]BatchSummary, error) {
	entries, err := os.ReadDir(m.sessionsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("scvsdk: list sessions: %w", err)
	}
	out := make([]BatchSummary, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		s, err := m.Load(id)
		if err != nil {
			continue
		}
		out = append(out, *summarizeBatch(m, s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// CleanupCandidates lists session files older than the given duration.
// It never deletes anything: the caller decides which ids to remove.
func (m *BatchManager) CleanupCandidates(olderThan time.Duration) ([]string, error) {
	entries, err := os.ReadDir(m.sessionsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	cutoff := time.Now().Add(-olderThan)
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".json"))
	}
	return out, nil
}

func (m *BatchManager) loadLocked(id string) (*BatchSession, error) {
	data, err := os.ReadFile(m.sessionPath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrSessionNotFound, id)
		}
		return nil, err
	}
	var s BatchSession
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("scvsdk: parse session %s: %w", id, err)
	}
	return &s, nil
}

func findBatch(s *BatchSession, state string) *Batch {
	for i := range s.Batches {
		if s.Batches[i].Status == state {
			return &s.Batches[i]
		}
	}
	return nil
}

func findRepo(s *BatchSession, id string) *BatchRepo {
	for i := range s.Repos {
		if s.Repos[i].ID == id {
			return &s.Repos[i]
		}
	}
	return nil
}

func repoIndex(s *BatchSession) map[string]*BatchRepo {
	out := make(map[string]*BatchRepo, len(s.Repos))
	for i := range s.Repos {
		out[s.Repos[i].ID] = &s.Repos[i]
	}
	return out
}

func (m *BatchManager) closeBatchIfSettled(s *BatchSession) {
	byID := repoIndex(s)
	for i := range s.Batches {
		b := &s.Batches[i]
		if b.Status != BatchStateInProgress {
			continue
		}
		all := true
		for _, rid := range b.RepoIDs {
			r := byID[rid]
			if r == nil || r.Status == RepoStatusPending || r.Status == RepoStatusRunning {
				all = false
				break
			}
		}
		if all {
			b.Status = BatchStateDone
		}
	}
}

func (m *BatchManager) refreshStatus(s *BatchSession) {
	sum := summarizeBatch(m, s)
	switch {
	case sum.Failed > 0:
		s.Status = BatchStatusFailed
	case sum.Done+sum.Skipped == sum.Total && sum.Total > 0:
		s.Status = BatchStatusDone
	default:
		s.Status = BatchStatusRunning
	}
}

func summarizeBatch(m *BatchManager, s *BatchSession) *BatchSummary {
	sum := &BatchSummary{
		SessionID:       s.SessionID,
		Status:          s.Status,
		CurrentBatchNum: s.CurrentBatchNum,
		TotalBatches:    len(s.Batches),
		BatchSize:       s.BatchSize,
		Total:           len(s.Repos),
		UpdatedAt:       s.UpdatedAt,
		StateFile:       m.sessionPath(s.SessionID),
	}
	for _, r := range s.Repos {
		switch r.Status {
		case RepoStatusDone:
			sum.Done++
		case RepoStatusFailed:
			sum.Failed++
		case RepoStatusSkipped:
			sum.Skipped++
		case RepoStatusRunning:
			sum.Running++
		default:
			sum.Pending++
		}
	}
	if sum.Total > 0 {
		sum.Percent = (sum.Done + sum.Failed + sum.Skipped) * 100 / sum.Total
	}
	return sum
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		h, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(h, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	return p
}

func nameFromSource(source string) string {
	base := filepath.Base(strings.TrimSuffix(source, "/"))
	base = strings.TrimSuffix(base, ".git")
	if base == "" || base == "." || base == "/" {
		return "repo"
	}
	return base
}
