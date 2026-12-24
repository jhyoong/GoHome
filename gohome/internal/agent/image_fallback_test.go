package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/anthropic"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// noVisionServer answers 400 to a request whose body holds image data and
// streams the fixture otherwise. It records, for each request, whether the
// body held image data.
type noVisionServer struct {
	*httptest.Server
	mu     sync.Mutex
	images []bool
}

func newNoVisionServer(t *testing.T, fixture string) *noVisionServer {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	s := &noVisionServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		hasImage := strings.Contains(string(body), "base64")
		s.mu.Lock()
		s.images = append(s.images, hasImage)
		s.mu.Unlock()
		if hasImage {
			http.Error(w, `{"error":{"message":"image input is not supported"}}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(data)
	}))
	t.Cleanup(s.Close)
	return s
}

// requests returns, for each request so far, whether it held image data.
func (s *noVisionServer) requests() []bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]bool(nil), s.images...)
}

// imageWires are the two wire clients, each with no retries.
var imageWires = []struct {
	name, fixture string
	client        func(url string) common.Client
}{
	{"anthropic", "../llm/anthropic/testdata/simple_text.sse", func(url string) common.Client {
		return anthropic.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "k", common.RetryPolicy{})
	}},
	{"openai", "../llm/openai/testdata/simple_text.sse", func(url string) common.Client {
		return openai.New(config.ModelConfig{BaseURL: url, ModelName: "m"}, "k", common.RetryPolicy{})
	}},
}

// newFallbackAgent returns an agent on client whose session has an image
// folder, and the path of a 10x10 PNG.
func newFallbackAgent(t *testing.T, client common.Client, fe *fakeRecorder) (*Agent, *session.Session, string) {
	t.Helper()
	a, sess, _ := newTestAgent(t, client, fe)
	sess.SetImageDir(filepath.Join(sess.CWD(), "session-images"))
	src := filepath.Join(t.TempDir(), "shot.png")
	imagetest.WritePNG(t, src, 10, 10)
	return a, sess, src
}

// countNotice returns how many notices equal text.
func countNotice(fe *fakeRecorder, text string) int {
	n := 0
	for _, s := range fe.notices() {
		if s == text {
			n++
		}
	}
	return n
}

func TestRun_ImageRejectedFallsBackToText(t *testing.T) {
	for _, wire := range imageWires {
		t.Run(wire.name, func(t *testing.T) {
			srv := newNoVisionServer(t, wire.fixture)
			fe := &fakeRecorder{}
			a, sess, src := newFallbackAgent(t, wire.client(srv.URL), fe)

			a.AddUserMessage(sess, UserInput{Text: "what is in " + src})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := srv.requests(); len(got) != 2 || !got[0] || got[1] {
				t.Fatalf("requests with images = %v, want [true false]", got)
			}
			if n := countNotice(fe, imagesRejectedNotice); n != 1 {
				t.Errorf("fallback notice shown %d times, want 1; notices %q", n, fe.notices())
			}
			if n := fe.count(EventError); n != 0 {
				t.Errorf("error events = %d, want 0", n)
			}
			// The history keeps the image block; only the request changed.
			if !common.HasImages(sess.History) {
				t.Error("history lost its image block")
			}

			// The next run sends no images and needs no failing request.
			a.AddUserMessage(sess, UserInput{Text: "and again " + src})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("second Run: %v", err)
			}
			if got := srv.requests(); len(got) != 3 || got[2] {
				t.Fatalf("requests with images = %v, want a third request without images", got)
			}
			if n := countNotice(fe, imagesRejectedNotice); n != 1 {
				t.Errorf("fallback notice shown %d times after the second run, want 1", n)
			}
		})
	}
}

func TestTurn_ToolResultImageRejectedFallsBackToText(t *testing.T) {
	for _, wire := range imageWires {
		t.Run(wire.name, func(t *testing.T) {
			srv := newNoVisionServer(t, wire.fixture)
			client := &recordingClient{Client: wire.client(srv.URL)}
			fe := &fakeRecorder{}
			a, sess, src := newFallbackAgent(t, client, fe)
			sess.History = []common.Message{
				{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "read it"}}},
				{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "read", InputJSON: `{}`}}},
				{Role: common.RoleTool, Content: []common.Block{{
					Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "Image: shot.png (10x10)",
					Images: []common.ImageRef{{Path: src, MediaType: "image/png", Width: 10, Height: 10, Source: "shot.png"}},
				}}},
			}

			if _, err := a.Turn(context.Background(), sess); err != nil {
				t.Fatalf("Turn: %v", err)
			}
			if got := srv.requests(); len(got) != 2 || !got[0] || got[1] {
				t.Fatalf("requests with images = %v, want [true false]", got)
			}
			res := client.last().Messages[2].Content[0]
			if res.ResultText != "Image: shot.png (10x10)\n[image not sent: shot.png]" || len(res.Images) != 0 {
				t.Errorf("sent tool result = %+v", res)
			}
		})
	}
}

// recordingClient records each request before passing it on.
type recordingClient struct {
	common.Client
	mu   sync.Mutex
	reqs []common.Request
}

func (c *recordingClient) Stream(ctx context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	return c.Client.Stream(ctx, req)
}

func (c *recordingClient) last() common.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reqs[len(c.reqs)-1]
}

func TestTurn_ImageFallbackOnlyForRejections(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"bad key", &common.StatusError{Prefix: "openai", Code: 401, Body: "no"}},
		{"forbidden", &common.StatusError{Prefix: "openai", Code: 403, Body: "no"}},
		{"unknown model", &common.StatusError{Prefix: "openai", Code: 404, Body: "no"}},
		{"server error", &common.StatusError{Prefix: "openai", Code: 500, Body: "boom"}},
		{"rate limit", fmt.Errorf("openai: http: %w", errors.New("http 429: slow down"))},
		{"header timeout", fmt.Errorf("openai: http: %w", common.ErrHeaderTimeout)},
		{"idle timeout", fmt.Errorf("openai: %w", common.ErrStreamIdle)},
		{"connection error", errors.New("openai: http: dial tcp: connection refused")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Err: tc.err}
			fe := &fakeRecorder{}
			a, sess, src := newFallbackAgent(t, client, fe)
			a.AddUserMessage(sess, UserInput{Text: "see " + src})

			if _, err := a.Turn(context.Background(), sess); !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if n := len(client.Requests()); n != 1 {
				t.Errorf("requests = %d, want 1", n)
			}
			if n := countNotice(fe, imagesRejectedNotice); n != 0 {
				t.Errorf("fallback notice shown %d times, want 0", n)
			}
			if a.State.ImagesOff() {
				t.Error("images were turned off")
			}
		})
	}
}

func TestTurn_RejectedWithoutImagesNotRetried(t *testing.T) {
	rejected := &common.StatusError{Prefix: "openai", Code: 400, Body: "bad"}
	client := &llmtest.Client{Err: rejected}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}}

	if _, err := a.Turn(context.Background(), sess); !errors.Is(err, rejected) {
		t.Fatalf("err = %v, want %v", err, rejected)
	}
	if n := len(client.Requests()); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestTurn_FallbackFailureReported(t *testing.T) {
	rejected := &common.StatusError{Prefix: "openai", Code: 400, Body: "bad"}
	client := &llmtest.Client{Err: rejected}
	fe := &fakeRecorder{}
	a, sess, src := newFallbackAgent(t, client, fe)
	a.AddUserMessage(sess, UserInput{Text: "see " + src})

	if _, err := a.Turn(context.Background(), sess); !errors.Is(err, rejected) {
		t.Fatalf("err = %v, want %v", err, rejected)
	}
	reqs := client.Requests()
	if len(reqs) != 2 || !common.HasImages(reqs[0].Messages) || common.HasImages(reqs[1].Messages) {
		t.Fatalf("got %d requests, want one with images then one without", len(reqs))
	}
	if n := fe.count(EventError); n != 1 {
		t.Errorf("error events = %d, want 1", n)
	}
}

func TestImageFallback_ResetOnModelSwitch(t *testing.T) {
	srv := newNoVisionServer(t, imageWires[1].fixture)
	client := imageWires[1].client(srv.URL)
	fe := &fakeRecorder{}
	a, sess, src := newFallbackAgent(t, client, fe)
	a.AddUserMessage(sess, UserInput{Text: "see " + src})
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !a.State.ImagesOff() {
		t.Fatal("images not turned off after the fallback")
	}

	a.State.SetClientAndModel(client, ModelSettings{Name: "vision-model", ConfigName: "vision"})
	if a.State.ImagesOff() {
		t.Fatal("images still off after a model switch")
	}
	a.AddUserMessage(sess, UserInput{Text: "again"})
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if got := srv.requests(); len(got) != 4 || !got[2] {
		t.Fatalf("requests with images = %v, want the first request after the switch to carry images", got)
	}
}

func TestSessionState_ImagesOff(t *testing.T) {
	s := NewSessionState(session.NewSession("s", t.TempDir(), "m", "c"), nil, nil)
	ms := s.ModelSettings()
	if !s.TurnImagesOff(ms) || !s.ImagesOff() {
		t.Fatal("TurnImagesOff did not turn images off")
	}
	if s.TurnImagesOff(ms) {
		t.Error("second TurnImagesOff reported a change")
	}
	// Same model again keeps the setting; a new model resets it.
	s.SetModelSettings(ms)
	if !s.ImagesOff() {
		t.Error("setting the same model reset images")
	}
	s.SetModelSettings(ModelSettings{Name: "other", ConfigName: "c2"})
	if s.ImagesOff() {
		t.Error("a new model did not reset images")
	}
	// A setting for a model that is no longer active is ignored.
	if s.TurnImagesOff(ms) || s.ImagesOff() {
		t.Error("TurnImagesOff for an old model turned images off")
	}
	// A session swap resets it.
	s.TurnImagesOff(s.ModelSettings())
	dir := t.TempDir()
	if err := s.Swap("new", SwapTarget{Session: session.NewSession("s2", dir, "x", "y"), Path: filepath.Join(dir, "s2.jsonl")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Writer().Close() })
	if s.ImagesOff() {
		t.Error("a session swap did not reset images")
	}
}

// When the request fails without its images too, the images were not the
// reason: they stay on, and there is no notice.
func TestTurn_ImagesStayOnWhenTextRetryFails(t *testing.T) {
	rejected := &common.StatusError{Prefix: "openai", Code: 400, Body: "context too long"}
	client := &llmtest.Client{Err: rejected}
	fe := &fakeRecorder{}
	a, sess, src := newFallbackAgent(t, client, fe)
	a.AddUserMessage(sess, UserInput{Text: "see " + src})

	if _, err := a.Turn(context.Background(), sess); !errors.Is(err, rejected) {
		t.Fatalf("err = %v, want %v", err, rejected)
	}
	if n := len(client.Requests()); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
	if n := countNotice(fe, imagesRejectedNotice); n != 0 || a.State.ImagesOff() {
		t.Errorf("notices = %d, images off = %v; want 0, false", n, a.State.ImagesOff())
	}
}
