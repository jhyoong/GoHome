package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// newMarker returns the path of a file that does not exist, as a JSON string
// too, and the JSON string of a shell command that creates it.
func newMarker(t *testing.T) (marker, path, command string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), "marker")
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	return marker, quote(marker), quote(fmt.Sprintf("echo x > '%s'", marker))
}

// checkNotRun fails unless call id got an error result that names the key and
// the right spelling, and marker was not created.
func checkNotRun(t *testing.T, hist []common.Message, id, key, want, marker string) {
	t.Helper()
	var res common.Block
	for _, msg := range hist {
		for _, b := range msg.Content {
			if b.Kind == common.BlockToolResult && b.ToolUseID == id {
				res = b
			}
		}
	}
	if !res.IsError || !strings.Contains(res.ResultText, `"`+key+`"`) || !strings.Contains(res.ResultText, `"`+want+`"`) {
		t.Errorf("result of %s = %+v, want an error that names %q and %q", id, res, key, want)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("the call ran: Stat(marker) = %v", err)
	}
}

// TestRun_WrongKeyIsNotRun sends calls whose keys a prompt and a tool read
// differently. No prompt opens, the call does not run and the run goes on.
func TestRun_WrongKeyIsNotRun(t *testing.T) {
	marker, path, command := newMarker(t)
	cases := []struct {
		name, tool, input string
		key, want         string
	}{
		{"shell, second key", "shell", `{"command":"ls","Command":` + command + `}`, "Command", "command"},
		{"shell, only key", "shell", `{"COMMAND":` + command + `}`, "COMMAND", "command"},
		{"shell, repeated key", "shell", `{"command":` + command + `,"command":null}`, "command", "command"},
		{"write, second key", "write", `{"path":"a.txt","content":"x","Path":` + path + `}`, "Path", "path"},
		{"write, only key", "write", `{"Path":` + path + `,"content":"x"}`, "Path", "path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := tools.NewRegistry()
			reg.Register(tools.ShellTool{})
			reg.Register(tools.WriteTool{})
			client := &llmtest.Client{Turns: [][]common.StreamEvent{toolUseTurn("t1", tc.tool, tc.input), finalTurn("ok")}}
			ap := &approver{}
			fe := &fakeRecorder{approvalFunc: ap.approve}
			a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			checkNotRun(t, sess.History, "t1", tc.key, tc.want, marker)
			if len(ap.asked) != 0 {
				t.Errorf("asked for %v, want no prompt", ap.asked)
			}
			if got := lastTextIn(sess.History); got != "ok" {
				t.Errorf("last reply = %q, want the run to go on", got)
			}
		})
	}
}

func TestRun_WrongKeyInSubagentIsNotRun(t *testing.T) {
	marker, _, command := newMarker(t)
	in := `{"command":"ls","Command":` + command + `}`
	r := newParkRig(t)
	ap := &approver{}
	p := r.start(ap, toolTurn("", "subagent:s1"), toolUseTurn("c1", "shell", in), finalTurn("child"), finalTurn("parent"))
	p.a.Tools.Register(tools.ShellTool{})
	if err := p.a.Run(context.Background(), p.sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r.stop(p)
	checkNotRun(t, r.load(r.childPath()).History, "c1", "Command", "command", marker)
	if !slices.Equal(ap.asked, []string{"s1"}) {
		t.Errorf("asked for %v, want s1 only", ap.asked)
	}
}

// TestResumeParked_WrongKeyIsNotRun resumes a session that is parked at such a
// call, in the main session and in a subagent. The call is parked with a tool
// that has no properties, as the real one would refuse it.
func TestResumeParked_WrongKeyIsNotRun(t *testing.T) {
	for _, child := range []bool{false, true} {
		t.Run(fmt.Sprintf("child=%v", child), func(t *testing.T) {
			marker, _, command := newMarker(t)
			in := `{"command":"ls","Command":` + command + `}`
			call := toolUseTurn("c1", "shell", in)
			turns, replies := [][]common.StreamEvent{call}, textTurns("done")
			if child {
				turns = [][]common.StreamEvent{toolTurn("", "subagent:s1"), call}
				replies = textTurns("child", "done")
			}

			r := newParkRig(t)
			p := r.start(&approver{park: []string{"c1"}}, turns...)
			p.a.Tools.Register(&fakeTool{name: "shell"})
			_ = p.a.Run(context.Background(), p.sess)
			r.stop(p)
			if p.sess.Parked == nil {
				t.Fatal("the run did not park")
			}

			ap := &approver{}
			p = r.start(ap, replies...)
			p.a.Tools.Register(tools.ShellTool{})
			p.resume(t)
			r.stop(p)
			path := r.path
			if child {
				path = r.childPath()
			}
			loaded := r.load(path)
			checkNotRun(t, loaded.History, "c1", "Command", "command", marker)
			checkHistory(t, loaded.History)
			if len(ap.asked) != 0 || p.sess.Parked != nil || loaded.Parked != nil {
				t.Errorf("asked %v, Parked %+v, loaded %+v, want none", ap.asked, p.sess.Parked, loaded.Parked)
			}
			if got := lastTextIn(p.sess.History); got != "done" {
				t.Errorf("last reply = %q, want done", got)
			}
		})
	}
}
