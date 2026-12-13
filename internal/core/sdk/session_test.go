package scvsdk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projanvil/langchain-golang/core/language"
	lcmessages "github.com/projanvil/langchain-golang/core/messages"
	"github.com/projanvil/langchain-golang/core/runnables"
	"github.com/projanvil/langchain-golang/core/schema"
	cortools "github.com/projanvil/langchain-golang/core/tools"
	"github.com/projanvil/scv/internal/core/kit"
	wocaengine "github.com/projanvil/woca/engine"
)

func TestSystemPromptForMode(t *testing.T) {
	if got := SystemPromptForMode(SkillModeComplete); got != documentSystemPrompt {
		t.Fatal("complete lane must keep the no-tool prompt")
	}
	got := SystemPromptForMode(SkillModeSession)
	if got != skillSessionSystemPrompt {
		t.Fatal("session lane must use the skill prompt")
	}
	if strings.Contains(got, "Do not call tools") {
		t.Fatal("session prompt must not forbid tool calls")
	}
	if !strings.Contains(got, "Skill tool") {
		t.Fatalf("session prompt = %q", got)
	}
}

func TestSkillLayout(t *testing.T) {
	want := filepath.Join("/tmp/scv/woca", ".woca", "skills", "scv")
	if got := SkillLayout("/tmp/scv/woca"); got != want {
		t.Fatalf("SkillLayout = %q, want %q", got, want)
	}
}

func TestNewSkillSessionInvokerOptions(t *testing.T) {
	cfg := Config{
		Provider: "openai", Model: "gpt-4o", APIKey: "k",
		ScvHome: "/tmp/scv-home", MaxTokens: 4096,
		SkillMode: SkillModeSession, SkillRoot: "/tmp/skill-root", MaxTurns: 6,
	}
	inv, err := newSkillSessionInvoker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var o wocaengine.Options
	for _, fn := range inv.opts {
		fn(&o)
	}
	if o.ConfigRoot != "/tmp/skill-root" {
		t.Fatalf("ConfigRoot = %q", o.ConfigRoot)
	}
	if o.Limits.MaxTurns != 6 {
		t.Fatalf("MaxTurns = %d", o.Limits.MaxTurns)
	}
	if len(o.Tools) != 2 || o.Tools[0].BuiltinName != "Read" || o.Tools[1].BuiltinName != "Skill" {
		t.Fatalf("Tools = %+v", o.Tools)
	}
	if o.Model.Provider != "openai" || o.Model.Name != "gpt-4o" || o.Model.APIKey != "k" {
		t.Fatalf("Model = %+v", o.Model)
	}
}

func TestNewSkillSessionInvokerDefaults(t *testing.T) {
	cfg := Config{
		Provider: "openai", Model: "gpt-4o", APIKey: "k",
		ScvHome: "/tmp/scv-home", SkillMode: SkillModeSession,
	}
	inv, err := newSkillSessionInvoker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var o wocaengine.Options
	for _, fn := range inv.opts {
		fn(&o)
	}
	if want := filepath.Join("/tmp/scv-home", "woca"); o.ConfigRoot != want {
		t.Fatalf("ConfigRoot = %q, want %q", o.ConfigRoot, want)
	}
	if o.Limits.MaxTurns != defaultMaxTurns {
		t.Fatalf("MaxTurns = %d", o.Limits.MaxTurns)
	}
}

func TestCollectTurn(t *testing.T) {
	ch := make(chan wocaengine.Event, 5)
	ch <- wocaengine.Event{Type: wocaengine.EventAssistant, Message: &wocaengine.Message{Content: "draft"}}
	ch <- wocaengine.Event{Type: wocaengine.EventToolStart}
	ch <- wocaengine.Event{Type: wocaengine.EventAssistant, Message: &wocaengine.Message{Content: "final body"}}
	ch <- wocaengine.Event{Type: wocaengine.EventResult, Result: &wocaengine.Result{Subtype: "success"}}
	close(ch)
	text, err := collectTurn(ch)
	if err != nil {
		t.Fatal(err)
	}
	if text != "final body" {
		t.Fatalf("text = %q", text)
	}
}

func TestCollectTurnResultTextWins(t *testing.T) {
	ch := make(chan wocaengine.Event, 2)
	ch <- wocaengine.Event{Type: wocaengine.EventAssistant, Message: &wocaengine.Message{Content: "draft"}}
	ch <- wocaengine.Event{Type: wocaengine.EventResult, Result: &wocaengine.Result{Text: "result text"}}
	close(ch)
	text, err := collectTurn(ch)
	if err != nil {
		t.Fatal(err)
	}
	if text != "result text" {
		t.Fatalf("text = %q", text)
	}
}

func TestCollectTurnErrorResult(t *testing.T) {
	ch := make(chan wocaengine.Event, 1)
	ch <- wocaengine.Event{Type: wocaengine.EventResult, Result: &wocaengine.Result{IsError: true, ErrorText: "max turns reached"}}
	close(ch)
	_, err := collectTurn(ch)
	if err == nil || !strings.Contains(err.Error(), "max turns reached") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateSkillMode(t *testing.T) {
	base := Config{Provider: "openai", Model: "gpt-4o", APIKey: "k"}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{SkillModeComplete, SkillModeSession} {
		cfg := base
		cfg.SkillMode = mode
		if err := cfg.Validate(); err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
	}
	cfg := base
	cfg.SkillMode = "bogus"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown skill_mode must fail")
	}
}

// fakeChatModel satisfies language.ChatModel so the session lane can be
// exercised end-to-end without calling a provider.
type fakeChatModel struct{ reply string }

func (f fakeChatModel) Invoke(_ context.Context, _ []lcmessages.Message, _ ...runnables.Option) (lcmessages.Message, error) {
	return lcmessages.AI(f.reply), nil
}
func (f fakeChatModel) Batch(_ context.Context, in [][]lcmessages.Message, _ ...runnables.Option) ([]lcmessages.Message, error) {
	out := make([]lcmessages.Message, len(in))
	for i := range in {
		out[i] = lcmessages.AI(f.reply)
	}
	return out, nil
}
func (f fakeChatModel) Stream(_ context.Context, _ []lcmessages.Message, _ ...runnables.Option) (runnables.Stream[lcmessages.Message], error) {
	return &fakeStream{msg: lcmessages.AI(f.reply)}, nil
}

type fakeStream struct {
	msg  lcmessages.Message
	done bool
}

func (s *fakeStream) Next(_ context.Context) (lcmessages.Message, bool, error) {
	if s.done {
		return lcmessages.Message{}, false, nil
	}
	s.done = true
	return s.msg, true, nil
}
func (s *fakeStream) Close() error                  { return nil }
func (f fakeChatModel) InputSchema() schema.Schema  { return schema.Schema{} }
func (f fakeChatModel) OutputSchema() schema.Schema { return schema.Schema{} }
func (f fakeChatModel) BindTools(_ []cortools.Tool) (language.ChatModel, error) {
	return f, nil
}
func (f fakeChatModel) Capabilities() language.ChatModelCapabilities {
	return language.ChatModelCapabilities{}
}

func TestSkillSessionInvokerRunsAskTurn(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".woca", "skills", "scv")
	if err := os.MkdirAll(filepath.Join(skillDir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: scv\ndescription: SCV analysis\n---\n\n# SCV\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "references", "run.md"),
		[]byte("# Run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Provider: "openai", Model: "gpt-4o", APIKey: "k",
		SkillMode: SkillModeSession, SkillRoot: root, MaxTurns: 4,
	}
	inv, err := newSkillSessionInvoker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	inv.opts = append(inv.opts, wocaengine.WithChatModel(fakeChatModel{reply: "# Generated doc\n\nBody."}))
	msgs := []lcmessages.Message{
		lcmessages.System(skillSessionSystemPrompt),
		lcmessages.Human("## Structure summary\n\nnone"),
	}
	res, err := inv.Invoke(context.Background(), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || !strings.Contains(lcmessages.Text(res[0]), "Generated doc") {
		t.Fatalf("res = %+v", res)
	}
}

func TestSessionMaterializesEmbeddedKit(t *testing.T) {
	root := t.TempDir()
	cfg := Config{
		Provider: "openai", Model: "gpt-4o", APIKey: "k",
		ScvHome: "/tmp/scv-home", Lang: "en", SkillMode: SkillModeSession,
		SkillRoot: root,
	}
	inv, err := newSkillSessionInvoker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dest := kit.KitDir(root)
	for _, name := range []string{"SKILL.md", "references/run.md", "commands/run.md", "references/templates/README.template.md"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Fatalf("embedded kit missing %s: %v", name, err)
		}
	}
	var o wocaengine.Options
	for _, fn := range inv.opts {
		fn(&o)
	}
	if o.ConfigRoot != root {
		t.Fatalf("ConfigRoot = %q", o.ConfigRoot)
	}
}

func TestKitLangMapping(t *testing.T) {
	for in, want := range map[string]string{"zh": "zh-cn", "zh-cn": "zh-cn", "en": "en", "": "en"} {
		if got := kitLang(in); got != want {
			t.Fatalf("kitLang(%q) = %q, want %q", in, got, want)
		}
	}
}
