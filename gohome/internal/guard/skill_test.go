package guard

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestCheck_SkillAlwaysAllowed checks that the skill tool runs without a
// prompt or a classifier call in every mode, including a refusing headless
// frontend.
// TestCheck_AlwaysAllowed checks that the skill and question tools run in
// every mode without a prompt or a classifier call.
func TestCheck_AlwaysAllowed(t *testing.T) {
	calls := []struct{ tool, in, summary string }{
		{"skill", `{"name":"x"}`, "skill"},
		{"question", `{"questions":[{"label":"DB","question":"Which database?"}]}`, "Which database?"},
	}
	for _, c := range calls {
		for _, mode := range []string{"normal", "auto", "yolo", "refuse"} {
			t.Run(c.tool+"/"+mode, func(t *testing.T) {
				fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
				if mode == "refuse" {
					fe.response = ApprovalDecision{Outcome: Refuse, Message: "refused"}
				}
				fc := &fakeClassifier{verdict: Verdict{Safe: false, Reason: "dangerous"}}
				g := NewGuard(emptyWhitelist(t), fe, nil)
				g.SetClassifier(fc)
				switch mode {
				case "auto":
					g.SetAuto(true)
				case "yolo":
					g.SetYolo(true)
				}
				dec, err := g.Check(context.Background(), "s", c.tool, json.RawMessage(c.in))
				if err != nil {
					t.Fatal(err)
				}
				if !dec.Allow || dec.Reason != c.tool || dec.Summary != c.summary {
					t.Errorf("got allow=%v reason=%q summary=%q", dec.Allow, dec.Reason, dec.Summary)
				}
				if fe.called || fc.calls != 0 {
					t.Errorf("frontend called %v, classifier calls %d", fe.called, fc.calls)
				}
			})
		}
	}
}

// TestSetConfigDirs_MissingDirUnderSymlink checks that a protected folder
// that does not exist yet still matches when its parent path holds a symlink.
// The write target is resolved through the symlink, so the folder must be too.
func TestSetConfigDirs_MissingDirUnderSymlink(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
	g := NewGuard(emptyWhitelist(t), fe, nil)
	g.SetConfigDirs(filepath.Join(link, ".agents", "skills"))
	g.SetYolo(true)
	in := pathInput(filepath.Join(link, ".agents", "skills", "x", "SKILL.md"))
	if _, err := g.Check(context.Background(), "s", "write", in); err != nil {
		t.Fatal(err)
	}
	if !fe.called || !fe.lastReq.ConfigWrite {
		t.Errorf("frontend called %v, ConfigWrite %v; want a config-write prompt", fe.called, fe.lastReq.ConfigWrite)
	}
}
