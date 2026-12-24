package scvsdk

import (
	"context"
	"errors"
	"fmt"
	"strings"

	lcmessages "github.com/projanvil/langchain-golang/core/messages"
	wocaengine "github.com/projanvil/woca/engine"
)

// wocaInvoker is the single seam between SCV and the WoCA engine. It
// satisfies supervisor.AgentInvoker (the docgen executor contract) while
// keeping every WoCA type private to this package.
//
// Each Invoke is one bare model call through engine.Complete: no agent
// graph, tools, permission gate, or checkpoint. A document-generation
// prompt is self-contained, so the full harness would only burn turns.
type wocaInvoker struct {
	opts []wocaengine.Option
}

// newWocaInvoker maps the four user-facing credentials onto WoCA options.
// The resolved key stays in memory; it is never logged or passed in argv.
func newWocaInvoker(cfg Config) (*wocaInvoker, error) {
	key, err := cfg.resolveAPIKey()
	if err != nil {
		return nil, err
	}
	opts := []wocaengine.Option{
		wocaengine.WithProvider(strings.TrimSpace(cfg.Provider)),
		wocaengine.WithModel(strings.TrimSpace(cfg.Model)),
		wocaengine.WithAPIKey(key),
		wocaengine.WithMaxTokens(cfg.MaxTokens),
	}
	if cfg.BaseURL != "" {
		opts = append(opts, wocaengine.WithBaseURL(strings.TrimSpace(cfg.BaseURL)))
	}
	if cfg.Temperature > 0 {
		opts = append(opts, wocaengine.WithTemperature(cfg.Temperature))
	}
	return &wocaInvoker{opts: opts}, nil
}

// newDocumentInvoker selects the model lane named by the resolved config.
// Complete stays the default; the session lane uses the woca Skill and
// Read tools. Both satisfy documentInvoker, so knowledgeGenerator is
// unchanged.
func newDocumentInvoker(cfg Config) (documentInvoker, error) {
	if cfg.SkillMode == SkillModeSession {
		return newSkillSessionInvoker(cfg)
	}
	return newWocaInvoker(cfg)
}

// Invoke implements supervisor.AgentInvoker. System messages become the
// system prompt; every other message becomes the user prompt. The last
// assistant message of the reply is the document text.
func (w *wocaInvoker) Invoke(ctx context.Context, msgs []lcmessages.Message) ([]lcmessages.Message, error) {
	system, user := splitMessages(msgs)
	if strings.TrimSpace(user) == "" {
		return nil, errors.New("scvsdk: document prompt is empty")
	}
	out, err := wocaengine.Complete(ctx, system, user, w.opts...)
	if err != nil {
		return nil, fmt.Errorf("scvsdk: model invocation: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return nil, errors.New("scvsdk: model returned empty document text")
	}
	return []lcmessages.Message{lcmessages.AI(out)}, nil
}

// splitMessages separates system instructions from the user payload.
// Content blocks are read through messages.Text so both plain Content
// and ContentBlocks-shaped messages work.
func splitMessages(msgs []lcmessages.Message) (system, user string) {
	var sys, usr []string
	for _, m := range msgs {
		text := strings.TrimSpace(lcmessages.Text(m))
		if text == "" {
			continue
		}
		if m.Role == lcmessages.RoleSystem {
			sys = append(sys, text)
			continue
		}
		usr = append(usr, text)
	}
	return strings.Join(sys, "\n\n"), strings.Join(usr, "\n\n")
}

// wocaProviders lists the provider labels BuildModel accepts. The list is
// read from the pinned WoCA engine release, never copied. Vendor gateways
// ride anthropic/openai with a BaseURL.
func wocaProviders() []string {
	src := wocaengine.Providers()
	out := make([]string, len(src))
	for i, p := range src {
		out[i] = string(p)
	}
	return out
}

// TestModel runs one small model call to verify a stored configuration.
// It uses the same WoCA options as document generation, without starting
// a run or writing any artifact.
func TestModel(ctx context.Context, cfg Config) (string, error) {
	if err := cfg.Validate(); err != nil {
		return "", err
	}
	inv, err := newWocaInvoker(cfg)
	if err != nil {
		return "", err
	}
	return wocaengine.Complete(ctx, "Reply with the single word OK.", "ping", inv.opts...)
}
