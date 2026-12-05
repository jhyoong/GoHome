package agent

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type fakeStateClient struct {
	name string
}

func (c *fakeStateClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent)
	close(ch)
	return ch, nil
}

func openTestWriter(t *testing.T) *session.Writer {
	t.Helper()
	w, err := session.OpenWriter(t.TempDir() + "/test.jsonl")
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestSwapWhileIdle(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	err := st.Swap("resume s2", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		return sess2, w2, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.Session().ID != "s2" {
		t.Errorf("session = %q, want s2", st.Session().ID)
	}
	if st.Writer() != w2 {
		t.Error("writer not updated")
	}
}

func TestSwapWhileBusy(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)
	st.MarkBusy()

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	err := st.Swap("resume s2", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		return sess2, w2, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.Session().ID != "s1" {
		t.Errorf("session should still be s1 while busy, got %q", st.Session().ID)
	}
}

func TestDrainPendingExecutesSwap(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)
	st.MarkBusy()

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	_ = st.Swap("resume s2", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		return sess2, w2, nil
	})

	st.MarkIdle()

	tag, err := st.DrainPending()
	if err != nil {
		t.Fatalf("drain error: %v", err)
	}
	if tag != "resume s2" {
		t.Errorf("tag = %q, want %q", tag, "resume s2")
	}
	if st.Session().ID != "s2" {
		t.Errorf("session = %q, want s2", st.Session().ID)
	}
}

func TestDrainPendingNoop(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	tag, err := st.DrainPending()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "" {
		t.Errorf("expected empty tag, got %q", tag)
	}
}

func TestClearPendingDiscardsSwap(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)
	st.MarkBusy()

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	_ = st.Swap("new", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		return sess2, w2, nil
	})

	st.ClearPending()
	st.MarkIdle()

	tag, err := st.DrainPending()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "" {
		t.Errorf("expected empty tag after clear, got %q", tag)
	}
	if st.Session().ID != "s1" {
		t.Error("session should remain s1 after clear")
	}
}

func TestSwapError(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	err := st.Swap("bad", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		return nil, nil, errors.New("writer open failed")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if st.Session().ID != "s1" {
		t.Error("session should remain s1 on swap error")
	}
}

func TestSwapClosureUsesOldWriter(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	var capturedWriter *session.Writer
	err := st.Swap("new s2", func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
		capturedWriter = oldWriter
		oldWriter.Emit(session.SessionEnd{Reason: "switch"})
		return sess2, w2, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedWriter != w1 {
		t.Error("closure did not receive the old writer")
	}
	if st.Writer() != w2 {
		t.Error("writer not updated after swap")
	}
}

func TestDrainPendingClosureUsesOldWriter(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)
	st.MarkBusy()

	sess2 := session.NewSession("s2", t.TempDir(), "m", "ep")
	w2 := openTestWriter(t)

	var capturedWriter *session.Writer
	_ = st.Swap("new s2", func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
		capturedWriter = oldWriter
		oldWriter.Emit(session.SessionEnd{Reason: "switch"})
		return sess2, w2, nil
	})

	st.MarkIdle()
	tag, err := st.DrainPending()
	if err != nil {
		t.Fatalf("drain error: %v", err)
	}
	if tag != "new s2" {
		t.Errorf("tag = %q, want %q", tag, "new s2")
	}
	if capturedWriter != w1 {
		t.Error("closure did not receive the old writer via DrainPending")
	}
	if st.Writer() != w2 {
		t.Error("writer not updated after drain")
	}
}

func TestSetModelSettingsUpdatesSession(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "m", "ep")
	w := openTestWriter(t)
	st := NewSessionState(sess, w, nil)

	want := ModelSettings{Name: "m2", ConfigName: "cfg-new", MaxTokens: 100, Thinking: common.ThinkingModeBudget, ThinkingBudget: 50, ReasoningEffort: "high"}
	st.SetModelSettings(want)
	if got := st.ModelSettings(); got != want {
		t.Errorf("ModelSettings = %+v, want %+v", got, want)
	}
	if got := st.Session().ModelConfig; got != "cfg-new" {
		t.Errorf("session ModelConfig = %q, want cfg-new", got)
	}
	if got := st.Session().Model; got != "m2" {
		t.Errorf("session Model = %q, want m2", got)
	}
}

// A resumed session run with a different model records the change, so
// loading the file again gives the current model.
func TestSetModelSettingsRecordsModelChange(t *testing.T) {
	path := t.TempDir() + "/s.jsonl"
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Emit(session.SessionStart{ID: "s1", CWD: "/tmp", Model: "old", ModelConfig: "old-cfg"})
	st := NewSessionState(session.NewSession("s1", "/tmp", "old", "old-cfg"), w, nil)

	st.SetModelSettings(ModelSettings{Name: "old", ConfigName: "old-cfg"}) // unchanged
	st.SetModelSettings(ModelSettings{Name: "new", ConfigName: "new-cfg"})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"type":"model_change"`); n != 1 {
		t.Fatalf("model_change records = %d, want 1:\n%s", n, data)
	}
	sess, _, err := session.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if sess.Model != "new" || sess.ModelConfig != "new-cfg" {
		t.Errorf("loaded model = %q/%q, want new/new-cfg", sess.Model, sess.ModelConfig)
	}
}

func TestClientGetterSetter(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "m", "ep")
	w := openTestWriter(t)

	fakeC := &fakeStateClient{name: "initial"}
	st := NewSessionState(sess, w, fakeC)

	if st.Client() != fakeC {
		t.Error("Client() did not return initial client")
	}

	fakeC2 := &fakeStateClient{name: "swapped"}
	st.SetClient(fakeC2)

	if st.Client() != fakeC2 {
		t.Error("Client() did not return swapped client after SetClient")
	}
}

func TestSetClientGuarded(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "m", "ep")
	w := openTestWriter(t)
	st := NewSessionState(sess, w, nil)

	c1 := &fakeStateClient{name: "c1"}
	c2 := &fakeStateClient{name: "c2"}

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			st.SetClient(c1)
		}()
		go func() {
			defer wg.Done()
			_ = st.Client()
		}()
	}
	wg.Wait()

	got := st.Client()
	if got != c1 && got != c2 {
		t.Error("Client() returned unexpected value after concurrent access")
	}
	_ = c2
}

func TestSetModelSettingsGuarded(t *testing.T) {
	sess1 := session.NewSession("s1", t.TempDir(), "m", "ep")
	w1 := openTestWriter(t)
	st := NewSessionState(sess1, w1, nil)

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st.SetModelSettings(ModelSettings{Name: "new-model"})
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = st.Model()
		}()
	}
	wg.Wait()
}

// TestClientAndModelPaired checks that a reader never sees the client of one
// model with the model name of another while a /model switch runs.
func TestClientAndModelPaired(t *testing.T) {
	sess := session.NewSession("s1", t.TempDir(), "a", "ep")
	st := NewSessionState(sess, nil, &fakeStateClient{name: "a"})
	st.SetModelSettings(ModelSettings{Name: "a"})

	ca := &fakeStateClient{name: "a"}
	cb := &fakeStateClient{name: "b"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 2000 {
			if i%2 == 0 {
				st.SetClientAndModel(cb, ModelSettings{Name: "b"})
			} else {
				st.SetClientAndModel(ca, ModelSettings{Name: "a"})
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
		}
		c, ms := st.ClientAndModel()
		if c.(*fakeStateClient).name != ms.Name {
			t.Fatalf("client %q paired with model %q", c.(*fakeStateClient).name, ms.Name)
		}
	}
}
