package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestNewClientErrors(t *testing.T) {
	t.Setenv("GOHOME_TEST_UNSET_KEY", "")
	s := config.Settings{ModelConfig: map[string]config.ModelConfig{
		"nokey": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "m", ContextWindow: 8000, APIKeyEnv: "GOHOME_TEST_UNSET_KEY"},
		"wire":  {Wire: "bogus", BaseURL: "http://127.0.0.1:1", ModelName: "m"},
		"ok":    {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "small", ContextWindow: 8000},
	}}

	if _, _, err := newClient(s, "missing"); err == nil || err.Error() != `model config "missing" not found` {
		t.Errorf("missing: err = %v", err)
	}
	if _, _, err := newClient(s, "nokey"); !errors.Is(err, config.ErrAPIKeyEnvNotSet) || !strings.HasPrefix(err.Error(), `model config "nokey": `) {
		t.Errorf("nokey: err = %v", err)
	}
	if _, _, err := newClient(s, "wire"); err == nil || !strings.Contains(err.Error(), `model config "wire": unknown wire "bogus"`) {
		t.Errorf("wire: err = %v", err)
	}
	client, mc, err := newClient(s, "ok")
	if err != nil || client == nil || mc.ModelName != "small" {
		t.Errorf("ok: client %v, mc %+v, err %v", client, mc, err)
	}
}

func TestActivateModel(t *testing.T) {
	s := config.Settings{ModelConfig: map[string]config.ModelConfig{
		"ok": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "small", ContextWindow: 8000},
	}}
	state := agent.NewSessionState(session.NewSession("s", t.TempDir(), "old", "old-cfg"), nil, nil)

	if _, err := activateModel(state, s, "missing"); err == nil {
		t.Error("missing config: err = nil")
	}
	mc, err := activateModel(state, s, "ok")
	if err != nil {
		t.Fatalf("activateModel: %v", err)
	}
	if ms := state.ModelSettings(); mc.ContextWindow != 8000 || ms.Name != "small" || ms.ConfigName != "ok" {
		t.Errorf("mc = %+v, settings = %+v", mc, ms)
	}
}

func TestPickModelKeyHint(t *testing.T) {
	t.Setenv("GOHOME_TEST_UNSET_KEY", "")
	a := &app{settings: config.Settings{
		DefaultModel: "m",
		ModelConfig: map[string]config.ModelConfig{
			"m": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "m", APIKeyEnv: "GOHOME_TEST_UNSET_KEY", ContextWindow: 1000},
		},
	}}
	err := a.pickModel("", false, false)
	if err == nil || !strings.HasSuffix(err.Error(), "\n  Set the variable, or remove apiKeyEnv if the server needs no key") {
		t.Errorf("err = %v", err)
	}
}

func TestPickModelFirstRun(t *testing.T) {
	a := &app{settings: config.Settings{ModelConfig: map[string]config.ModelConfig{}}}
	if err := a.pickModel("", false, false); err != nil || !a.needsWizard {
		t.Errorf("interactive: err %v, needsWizard %v", err, a.needsWizard)
	}
	a = &app{settings: config.Settings{ModelConfig: map[string]config.ModelConfig{}}}
	if err := a.pickModel("", true, false); err == nil || !strings.HasPrefix(err.Error(), "no model configured") {
		t.Errorf("headless: err = %v", err)
	}
}

func TestRunHeadlessJSONLRemovesBlankSession(t *testing.T) {
	for _, c := range []struct {
		stdin    string
		wantFile bool
	}{
		{`{"type":"exit"}` + "\n", false},
		{`{"type":"user_message","content":"hi"}` + "\n", true},
	} {
		dir := t.TempDir()
		wl := guard.LoadWhitelist("", "")
		dl := guard.LoadDenylist("", "")
		path := filepath.Join(dir, "s.jsonl")
		writer := sessiontest.OpenWriter(t, path)
		sess := session.NewSession("s1", dir, "m", "m")
		writer.Emit(session.SessionStart{ID: sess.ID, CWD: dir, Model: "m", ModelConfig: "m", StartedAt: sess.StartedAt})
		created := &createdFiles{}
		created.add(path)

		a := &app{
			home: dir, cwd: dir, cfgName: "m",
			mc:     config.ModelConfig{Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "m", ContextWindow: 32000},
			client: &llmtest.Client{Err: errors.New("boom")},
			wl:     wl, dl: dl, registry: tools.NewRegistry(),
			sess: sess, writer: writer, created: created,
		}
		if err := a.startState(); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		runHeadless(headlessRun{
			app:    a,
			prompt: "-", verbose: true, policy: headless.PolicyDeny,
			stdin: strings.NewReader(c.stdin), stdout: &stdout, stderr: &stderr,
		})

		_, err := os.Stat(path)
		if got := err == nil; got != c.wantFile {
			t.Errorf("stdin %q: file exists = %v, want %v", c.stdin, got, c.wantFile)
		}
		if c.wantFile {
			data, _ := os.ReadFile(path)
			if strings.Contains(string(data), `"turn_done"`) {
				t.Errorf("session file has a turn_done line:\n%s", data)
			}
		}
	}
}

func TestInputLoopOnRunEnd(t *testing.T) {
	dir := t.TempDir()
	writer := sessiontest.OpenWriter(t, filepath.Join(dir, "s.jsonl"))
	sess := session.NewSession("s1", dir, "m", "m")
	state := agent.NewSessionState(sess, writer, &llmtest.Client{Err: errors.New("boom")})
	state.SetModelSettings(agent.ModelSettings{Name: "m", ContextWindow: 32000})
	wl := guard.LoadWhitelist("", "")
	fe := headless.NewInteractiveFrontend(strings.NewReader(
		`{"type":"user_message","content":"a"}`+"\n"+`{"type":"user_message","content":"b"}`+"\n"),
		&bytes.Buffer{}, headless.Options{Policy: headless.PolicyDeny})
	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    guard.NewGuard(wl, fe, nil),
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	var errs []error
	loop := &inputLoop{a: a, fe: fe, onRunEnd: func(err error) { errs = append(errs, err) }}
	loop.run(context.Background())

	if len(errs) != 2 {
		t.Fatalf("onRunEnd called %d times, want 2", len(errs))
	}
	for i, err := range errs {
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("run %d: err = %v, want boom", i, err)
		}
	}
	if n := len(sess.History); n < 2 {
		t.Errorf("history has %d messages, want both user messages", n)
	}
}

func TestBuildRegistry_Skill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nDo x.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		set  *skills.Set
		want bool
	}{
		{"enabled skill", skills.Scan(root, "", nil), true},
		{"nil set", nil, false},
		{"only disabled skills", skills.Scan(root, "", []string{"x"}), false},
		{"no skills", skills.Scan(t.TempDir(), "", nil), false},
	}
	for _, c := range cases {
		reg, err := buildRegistry(config.Settings{}, c.set)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := reg.Get("skill"); ok != c.want {
			t.Errorf("%s: skill registered = %v, want %v", c.name, ok, c.want)
		}
	}
}

func TestHeadlessQuestionTool(t *testing.T) {
	for _, p := range []headless.Policy{headless.PolicyDeny, headless.PolicyAuto, headless.PolicyAsk, headless.PolicyYolo} {
		dir := t.TempDir()
		wl := guard.LoadWhitelist("", "")
		dl := guard.LoadDenylist("", "")
		a := &app{
			home: dir, cwd: dir, cfgName: "m",
			mc:       config.ModelConfig{Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "m", ContextWindow: 32000},
			settings: config.Settings{}.WithDefaults(),
			client:   &llmtest.Client{},
			wl:       wl, dl: dl, registry: tools.NewRegistry(),
			sess:    session.NewSession("s1", dir, "m", "m"),
			writer:  sessiontest.OpenWriter(t, filepath.Join(dir, "s.jsonl")),
			created: &createdFiles{},
		}
		if err := a.startState(); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		runHeadless(headlessRun{app: a, prompt: "-", verbose: true, policy: p,
			stdin: strings.NewReader(`{"type":"exit"}` + "\n"), stdout: &stdout, stderr: &stderr})
		if _, ok := a.registry.Get("subagent"); !ok {
			t.Fatalf("%s: the run did not start: %s", p, stderr.String())
		}
		if _, ok := a.registry.Get("question"); ok != (p == headless.PolicyAsk) {
			t.Errorf("%s: question registered = %v", p, ok)
		}
	}
}

type askFrontend struct{ reqs []guard.ApprovalRequest }

func (f *askFrontend) RequestApproval(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	f.reqs = append(f.reqs, req)
	return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
}

func TestNewGuard_SkillDirWritesAsk(t *testing.T) {
	cwd, userHome := t.TempDir(), t.TempDir()
	wl := guard.LoadWhitelist(filepath.Join(cwd, "none1.json"), filepath.Join(cwd, "none2.json"))
	a := &app{home: filepath.Join(userHome, ".gohome"), userHome: userHome, cwd: cwd, wl: wl}
	targets := map[string]string{
		"write": filepath.Join(cwd, ".agents", "skills", "x", "SKILL.md"),
		"edit":  filepath.Join(userHome, ".agents", "skills", "x", "SKILL.md"),
	}
	for tool, path := range targets {
		fe := &askFrontend{}
		g := a.newGuard(fe)
		g.SetYolo(true)
		in, _ := json.Marshal(map[string]string{"path": path, "content": "x", "old_string": "a", "new_string": "b"})
		if _, err := g.Check(context.Background(), "s", tool, in); err != nil {
			t.Fatal(err)
		}
		if len(fe.reqs) != 1 || !fe.reqs[0].ConfigWrite {
			t.Errorf("%s %s: requests %+v, want one config-write prompt", tool, path, fe.reqs)
		}
	}
}

func TestSkillCommandWarnings(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"model", "review"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := skillCommandWarnings(skills.Scan(root, "", nil))
	want := []string{"Skill model has the name of a built-in command: /model runs the built-in. The model can still load the skill."}
	if !slices.Equal(got, want) {
		t.Errorf("warnings = %q, want %q", got, want)
	}
	if got := skillCommandWarnings(nil); len(got) != 0 {
		t.Errorf("nil set: %q", got)
	}
}

func TestCompactConfig_ReattachSkills(t *testing.T) {
	if compactConfig(config.Settings{}).ReattachSkills {
		t.Error("ReattachSkills on by default")
	}
	on := true
	if !compactConfig(config.Settings{Skills: &config.SkillsConfig{ReattachOnCompact: &on}}).ReattachSkills {
		t.Error("ReattachSkills off with skills.reattachOnCompact true")
	}
}

func TestNewGuard_SymlinkedSkillFolderWritesAsk(t *testing.T) {
	cwd, userHome := t.TempDir(), t.TempDir()
	real := filepath.Join(cwd, ".claude", "skills", "review")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "SKILL.md"), []byte("---\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillsDir := filepath.Join(cwd, ".agents", "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(skillsDir, "review")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	wl := guard.LoadWhitelist(filepath.Join(cwd, "none1.json"), filepath.Join(cwd, "none2.json"))
	a := &app{home: filepath.Join(userHome, ".gohome"), userHome: userHome, cwd: cwd, wl: wl,
		skills: skills.Scan(skillsDir, "", []string{"review"})}
	for _, path := range []string{filepath.Join(skillsDir, "review", "SKILL.md"), filepath.Join(real, "SKILL.md")} {
		fe := &askFrontend{}
		g := a.newGuard(fe)
		g.SetYolo(true)
		in, _ := json.Marshal(map[string]string{"path": path, "old_string": "a", "new_string": "b"})
		if _, err := g.Check(context.Background(), "s", "edit", in); err != nil {
			t.Fatal(err)
		}
		if len(fe.reqs) != 1 || !fe.reqs[0].ConfigWrite {
			t.Errorf("edit %s: requests %+v, want one config-write prompt", path, fe.reqs)
		}
	}
}

func TestNewGuard_TargetsOfSkippedSkillLinksAsk(t *testing.T) {
	cwd := t.TempDir()
	skillsDir := filepath.Join(cwd, ".agents", "skills")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skip("symlinks not supported:", err)
		}
	}
	shared := filepath.Join(cwd, "shared")
	write(filepath.Join(shared, "bad", "SKILL.md"), "no frontmatter")
	write(filepath.Join(shared, "empty", "notes.md"), "x")
	write(filepath.Join(shared, "body.md"), "---\ndescription: d\n---\n")
	write(filepath.Join(skillsDir, "linked-file", "notes.md"), "x")
	link(filepath.Join(shared, "bad"), filepath.Join(skillsDir, "bad"))
	link(filepath.Join(shared, "empty"), filepath.Join(skillsDir, "empty"))
	link(filepath.Join(shared, "missing"), filepath.Join(skillsDir, "missing"))
	link(filepath.Join(shared, "body.md"), filepath.Join(skillsDir, "linked-file", "SKILL.md"))

	a := &app{home: filepath.Join(cwd, "home"), userHome: cwd, cwd: cwd,
		wl: guard.LoadWhitelist("", ""), skills: skills.Scan(skillsDir, "", nil)}
	for rel, want := range map[string]bool{
		"bad/SKILL.md":     true,
		"empty/SKILL.md":   true,
		"missing/SKILL.md": true,
		"body.md":          true,
		"other/SKILL.md":   false,
	} {
		fe := &askFrontend{}
		g := a.newGuard(fe)
		g.SetYolo(true)
		in, _ := json.Marshal(map[string]string{"path": filepath.Join(shared, filepath.FromSlash(rel)), "content": "x"})
		if _, err := g.Check(context.Background(), "s", "write", in); err != nil {
			t.Fatal(err)
		}
		if asked := len(fe.reqs) == 1; asked != want {
			t.Errorf("write %s asked = %v, want %v", rel, asked, want)
		}
	}
}

func TestTUISkillWarnings(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{"model": "---\ndescription: d\n---\n", "broken": "---\nname: broken\n---\n"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set := skills.Scan(root, "", nil)
	got := tuiSkillWarnings(set)
	if len(got) != 2 || !strings.Contains(got[0], "no description") || !strings.Contains(got[1], "built-in command") {
		t.Errorf("warnings = %q", got)
	}
	if d := set.Describe(true); !strings.Contains(d, "Skill model has the name of a built-in command") {
		t.Errorf("/skills view has no built-in name warning:\n%s", d)
	}
	if got := tuiSkillWarnings(nil); len(got) != 0 {
		t.Errorf("nil set: %q", got)
	}
}
