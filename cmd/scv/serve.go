package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/cli"
	"github.com/projanvil/scv/internal/cli/kb"
	"github.com/projanvil/scv/internal/core/env"
	"github.com/projanvil/scv/internal/core/sdk"
)

// newServeCmd exposes the SCV HTTP service. Other languages start runs
// and configure the model through this surface instead of importing Go.
func newServeCmd(o *cli.Options) *cobra.Command {
	var addr string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the SCV HTTP service for other languages",
		Long: "Serve REST + SSE endpoints under /api/v1. The service reads and\n" +
			"writes <scv-home>/config.json; a literal API key goes to\n" +
			"<scv-home>/.scv_api_key with mode 0600.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := o.Home()
			if err != nil {
				return err
			}
			s := &apiServer{home: home, o: o}
			srv := &http.Server{
				Addr:              addr,
				Handler:           s.routes(),
				ReadHeaderTimeout: 10 * time.Second,
			}
			go func() {
				<-cmd.Context().Done()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = srv.Shutdown(ctx)
			}()
			fmt.Fprintf(cmd.ErrOrStderr(), "scv serve: listening on %s (home %s)\n", addr, home)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:7788", "listen address")
	return cmd
}

type apiServer struct {
	home string
	o    *cli.Options
}

func (s *apiServer) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/healthz", s.healthz)
	m.HandleFunc("GET /api/v1/env", s.envInfo)
	m.HandleFunc("GET /api/v1/model", s.getModel)
	m.HandleFunc("PUT /api/v1/model", s.putModel)
	m.HandleFunc("POST /api/v1/model/test", s.testModel)
	m.HandleFunc("GET /api/v1/jobs", s.listJobs)
	m.HandleFunc("POST /api/v1/runs", s.startRun)
	m.HandleFunc("GET /api/v1/jobs/{id}", s.getJob)
	m.HandleFunc("GET /api/v1/jobs/{id}/events", s.streamEvents)
	m.HandleFunc("GET /api/v1/jobs/{id}/progress", s.getProgress)
	m.HandleFunc("POST /api/v1/jobs/{id}/cancel", s.cancelJob)
	m.HandleFunc("POST /api/v1/jobs/{id}/resume", s.resumeJob)
	return m
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, errCode string, err error) {
	writeJSON(w, code, map[string]any{
		"error": map[string]any{"code": errCode, "message": err.Error()},
	})
}

func (s *apiServer) configPath() (string, error) { return s.o.ConfigPath() }

func (s *apiServer) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "home": s.home})
}

func (s *apiServer) envInfo(w http.ResponseWriter, _ *http.Request) {
	snap, err := env.DiscoverEnsuringLayout(env.Options{ScvHome: s.home})
	if snap == nil {
		writeError(w, http.StatusInternalServerError, "ENV_DISCOVERY_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// getModel returns the effective model config with the API key redacted.
func (s *apiServer) getModel(w http.ResponseWriter, _ *http.Request) {
	path, err := s.configPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_PATH", err)
		return
	}
	cfg, err := scvsdk.LoadConfig(path, s.home)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_READ", err)
		return
	}
	writeJSON(w, http.StatusOK, cfg.Redacted())
}

// putModel merges the request body into the stored config and persists it.
// A literal api_key is written to <scv-home>/.scv_api_key (0600); config.json
// holds only a file: reference.
func (s *apiServer) putModel(w http.ResponseWriter, r *http.Request) {
	path, err := s.configPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_PATH", err)
		return
	}
	var in scvsdk.Config
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", err)
		return
	}
	stored, err := scvsdk.LoadConfig(path, s.home)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_READ", err)
		return
	}
	merged := mergeModel(stored, in)
	merged.ScvHome = s.home
	if err := scvsdk.SaveConfig(path, merged); err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_WRITE", err)
		return
	}
	writeJSON(w, http.StatusOK, merged.Redacted())
}

func mergeModel(base, in scvsdk.Config) scvsdk.Config {
	out := base
	if in.Provider != "" {
		out.Provider = in.Provider
	}
	if in.BaseURL != "" {
		out.BaseURL = in.BaseURL
	}
	if in.Model != "" {
		out.Model = in.Model
	}
	if in.APIKey != "" {
		out.APIKey = in.APIKey
	}
	if in.Lang != "" {
		out.Lang = in.Lang
	}
	if in.TimeoutS > 0 {
		out.TimeoutS = in.TimeoutS
	}
	// Retry is omitempty, so a zero in the body means "not supplied"
	// rather than "set to zero". Use the CLI --retry 0 to disable retries.
	if in.Retry > 0 {
		out.Retry = in.Retry
	}
	if in.MaxTokens > 0 {
		out.MaxTokens = in.MaxTokens
	}
	if in.Temperature > 0 {
		out.Temperature = in.Temperature
	}
	if len(in.Languages) > 0 {
		out.Languages = in.Languages
	}
	if len(in.Extensions) > 0 {
		out.Extensions = in.Extensions
	}
	if in.AssetsRoot != "" {
		out.AssetsRoot = in.AssetsRoot
	}
	if in.SkillMode != "" {
		out.SkillMode = in.SkillMode
	}
	if in.SkillRoot != "" {
		out.SkillRoot = in.SkillRoot
	}
	if in.SkillSource != "" {
		out.SkillSource = in.SkillSource
	}
	if in.MaxTurns > 0 {
		out.MaxTurns = in.MaxTurns
	}
	return out
}

func (s *apiServer) testModel(w http.ResponseWriter, r *http.Request) {
	path, err := s.configPath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_PATH", err)
		return
	}
	cfg, err := scvsdk.LoadConfig(path, s.home)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_READ", err)
		return
	}
	out, err := scvsdk.TestModel(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusBadGateway, "MODEL_TEST_FAILED", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "reply": out})
}

func (s *apiServer) listJobs(w http.ResponseWriter, _ *http.Request) {
	jobs, err := scvsdk.ListJobs(s.home)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "JOBS_LIST", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

// startRun uses a background root context: the HTTP request context ends
// when the response is written, but the run must outlive the request.
func (s *apiServer) startRun(w http.ResponseWriter, r *http.Request) {
	var req scvsdk.RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", err)
		return
	}
	if req.Source == "" {
		writeError(w, http.StatusBadRequest, "MISSING_SOURCE", errors.New("source is required"))
		return
	}
	cfg, err := kb.Config(s.o)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_READ", err)
		return
	}
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "MODEL_NOT_CONFIGURED", err)
		return
	}
	client, err := scvsdk.New(context.Background(), cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CLIENT_INIT", err)
		return
	}
	wf, err := client.Run(context.Background(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "RUN_START", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":       wf.JobID(),
		"resumed_from": wf.ResumedFrom(),
	})
}

func (s *apiServer) open(id string) (*scvsdk.Workflow, error) {
	return scvsdk.NewReadOnly(s.home).Open(context.Background(), id)
}

func (s *apiServer) getJob(w http.ResponseWriter, r *http.Request) {
	wf, err := s.open(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", err)
		return
	}
	st, err := wf.Status(context.Background())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "JOB_READ", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *apiServer) getProgress(w http.ResponseWriter, r *http.Request) {
	wf, err := s.open(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", err)
		return
	}
	p, err := wf.Progress(context.Background())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PROGRESS_READ", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// streamEvents emits SSE data frames from the durable event log. The loop
// polls the log until the job reaches a terminal state or the client goes
// away, so other languages can follow progress without a Go dependency.
func (s *apiServer) streamEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", errors.New("response writer does not support flushing"))
		return
	}
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		wf, err := s.open(id)
		if err != nil {
			fmt.Fprintf(w, "event: error\ndata: %q\n\n", err.Error())
			flusher.Flush()
			return
		}
		events, err := wf.Events(context.Background(), since)
		if err != nil {
			fmt.Fprintf(w, "event: error\ndata: %q\n\n", err.Error())
			flusher.Flush()
			return
		}
		for _, ev := range events {
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			if ev.Seq > since {
				since = ev.Seq
			}
		}
		flusher.Flush()
		st, err := wf.Status(context.Background())
		if err == nil && scvsdk.IsTerminal(st.State) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (s *apiServer) cancelJob(w http.ResponseWriter, r *http.Request) {
	state, err := scvsdk.CancelJob(s.home, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusConflict, "JOB_NOT_CANCELLABLE", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": state, "cancelled": true})
}

func (s *apiServer) resumeJob(w http.ResponseWriter, r *http.Request) {
	cfg, err := kb.Config(s.o)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CONFIG_READ", err)
		return
	}
	client, err := scvsdk.New(context.Background(), cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CLIENT_INIT", err)
		return
	}
	wf, err := client.Resume(context.Background(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "RESUME_FAILED", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":       wf.JobID(),
		"resumed_from": wf.ResumedFrom(),
	})
}
