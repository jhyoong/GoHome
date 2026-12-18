package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// prepare prepares the images at paths, as headless does before a message.
func prepare(t *testing.T, paths ...string) []imgpkg.Prepared {
	t.Helper()
	out, err := imgpkg.PreparePaths(paths)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// newImageAgent returns a test agent whose session has an image folder, and
// a temp folder for source files.
func newImageAgent(t *testing.T, fe *fakeRecorder) (*Agent, *session.Session, *session.Writer, string) {
	t.Helper()
	a, sess, w := newTestAgent(t, &llmtest.Client{}, fe)
	sess.SetImageDir(filepath.Join(sess.CWD(), "session-images"))
	return a, sess, w, t.TempDir()
}

// savedUserMessages returns the content of each user_message in the session file.
func savedUserMessages(t *testing.T, w *session.Writer, sess *session.Session) [][]common.Block {
	t.Helper()
	var out [][]common.Block
	for _, line := range readJSONLEvents(t, w, filepath.Join(sess.CWD(), "session.jsonl")) {
		if string(line["type"]) != `"user_message"` {
			continue
		}
		var blocks []common.Block
		if err := json.Unmarshal(line["content"], &blocks); err != nil {
			t.Fatalf("decode content: %v", err)
		}
		out = append(out, blocks)
	}
	return out
}

// checkImageBlocks checks that blocks are one text block holding text,
// followed by one image block per source in srcs.
func checkImageBlocks(t *testing.T, blocks []common.Block, text string, imageDir string, srcs ...string) {
	t.Helper()
	if len(blocks) != 1+len(srcs) {
		t.Fatalf("got %d blocks, want %d: %+v", len(blocks), 1+len(srcs), blocks)
	}
	if blocks[0].Kind != common.BlockText || blocks[0].Text != text {
		t.Errorf("block 0 = %+v, want text %q", blocks[0], text)
	}
	for i, src := range srcs {
		b := blocks[i+1]
		if b.Kind != common.BlockImage || len(b.Images) != 1 {
			t.Fatalf("block %d = %+v, want an image block", i+1, b)
		}
		if img := b.Images[0]; img.Source != src || filepath.Dir(img.Path) != imageDir || img.Width != 10 || img.Height != 10 {
			t.Errorf("block %d image = %+v, want a 10x10 copy of %s in %s", i+1, b.Images[0], src, imageDir)
		}
	}
}

func TestAddUserMessage_AttachesPathFromText(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, w, tmp := newImageAgent(t, fe)
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	text := "see " + src

	a.AddUserMessage(sess, UserInput{Text: text})

	if len(sess.History) != 1 || sess.History[0].Role != common.RoleUser {
		t.Fatalf("history = %+v, want one user message", sess.History)
	}
	checkImageBlocks(t, sess.History[0].Content, text, sess.ImageDir(), src)
	saved := savedUserMessages(t, w, sess)
	if len(saved) != 1 {
		t.Fatalf("saved %d user messages, want 1", len(saved))
	}
	checkImageBlocks(t, saved[0], text, sess.ImageDir(), src)

	ev, ok := fe.first(EventUserImages)
	if !ok || len(ev.Images) != 1 || ev.Images[0].Source != src || ev.SessionID != sess.ID {
		t.Errorf("EventUserImages = %+v (found %v), want one image of %s", ev, ok, src)
	}
}

func TestAddUserMessage_ExplicitImages(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _, tmp := newImageAgent(t, fe)
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)

	// The path is given explicitly and also named in the text: one image.
	a.AddUserMessage(sess, UserInput{Text: "hi " + src, Images: prepare(t, src)})

	checkImageBlocks(t, sess.History[0].Content, "hi "+src, sess.ImageDir(), src)
	if n := fe.count(EventUserImages); n != 1 {
		t.Errorf("EventUserImages count = %d, want 1", n)
	}
}

// TestAddUserMessage_PreparedImageNotDecodedAgain checks that an image
// prepared before the message is saved as is: the source is not read again,
// so the image attaches even after the source is gone.
func TestAddUserMessage_PreparedImageNotDecodedAgain(t *testing.T) {
	a, sess, _, tmp := newImageAgent(t, &fakeRecorder{})
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	prepared, err := imgpkg.PreparePaths([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}

	a.AddUserMessage(sess, UserInput{Text: "hi", Images: prepared})

	checkImageBlocks(t, sess.History[0].Content, "hi", sess.ImageDir(), src)
}

func TestAddUserMessage_ExplicitImageNotInText(t *testing.T) {
	a, sess, _, tmp := newImageAgent(t, &fakeRecorder{})
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)

	a.AddUserMessage(sess, UserInput{Text: "hi", Images: prepare(t, src)})

	checkImageBlocks(t, sess.History[0].Content, "hi", sess.ImageDir(), src)
}

func TestAddUserMessage_BadImageStillSends(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, w, tmp := newImageAgent(t, fe)
	bad := filepath.Join(tmp, "bad.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(tmp, "notes.txt")
	if err := os.WriteFile(notes, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := bad + " " + notes + " " + filepath.Join(tmp, "missing.png")

	a.AddUserMessage(sess, UserInput{Text: text})

	checkImageBlocks(t, sess.History[0].Content, text, sess.ImageDir())
	saved := savedUserMessages(t, w, sess)
	if len(saved) != 1 {
		t.Fatalf("saved %d user messages, want 1", len(saved))
	}
	checkImageBlocks(t, saved[0], text, sess.ImageDir())

	notices := fe.notices()
	if len(notices) != 1 || !strings.HasPrefix(notices[0], "Could not attach image "+bad+": ") {
		t.Errorf("notices = %q, want one 'Could not attach image %s: ...'", notices, bad)
	}
	if n := fe.count(EventUserImages); n != 0 {
		t.Errorf("EventUserImages count = %d, want 0", n)
	}
}

// TestDeliverSteer_ImagesOnSteerEvent checks that a steer's images go on
// EventSteerDelivered, not on a separate EventUserImages: the TUI adds the
// steer entry only on EventSteerDelivered.
func TestDeliverSteer_ImagesOnSteerEvent(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _, tmp := newImageAgent(t, fe)
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	text := "look at " + src

	a.deliverSteer(sess, text)

	checkImageBlocks(t, sess.History[0].Content, text, sess.ImageDir(), src)
	if n := fe.count(EventUserImages); n != 0 {
		t.Errorf("EventUserImages count = %d, want 0", n)
	}
	ev, ok := fe.first(EventSteerDelivered)
	if !ok || ev.SteerText != text || len(ev.Images) != 1 || ev.Images[0].Source != src {
		t.Errorf("EventSteerDelivered = %+v (found %v), want text %q and one image", ev, ok, text)
	}
}

// imageTool returns a result that carries one image.
type imageTool struct{ ref common.ImageRef }

func (imageTool) Name() string                 { return "img" }
func (imageTool) Description() string          { return "img" }
func (imageTool) InputSchema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t imageTool) Execute(context.Context, json.RawMessage) (tools.Result, error) {
	return tools.Result{Content: "Image: a.png (10x10)", Images: []common.ImageRef{t.ref}}, nil
}

func TestRecordToolResult_Images(t *testing.T) {
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.png", MediaType: "image/png", Width: 10, Height: 10, Source: "a.png"}
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "img", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, finalTurn("done")}}
	reg := tools.NewRegistry()
	reg.Register(imageTool{ref: ref})
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var block *common.Block
	for _, msg := range sess.History {
		for i, b := range msg.Content {
			if b.Kind == common.BlockToolResult {
				block = &msg.Content[i]
			}
		}
	}
	if block == nil || len(block.Images) != 1 || block.Images[0] != ref {
		t.Fatalf("tool result block = %+v, want one image %+v", block, ref)
	}

	if err := a.State.Writer().Close(); err != nil {
		t.Fatal(err)
	}
	var saved []session.ToolResult
	for _, line := range readJSONLLines(t, filepath.Join(sess.CWD(), "session.jsonl")) {
		if string(line["type"]) != `"tool_result"` {
			continue
		}
		var tr session.ToolResult
		if err := json.Unmarshal(line["images"], &tr.Images); err != nil {
			t.Fatalf("decode images: %v", err)
		}
		saved = append(saved, tr)
	}
	if len(saved) != 1 || len(saved[0].Images) != 1 || saved[0].Images[0] != ref {
		t.Errorf("saved tool results = %+v, want one with image %+v", saved, ref)
	}
}

func TestEstimateTokens_CountsImages(t *testing.T) {
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, &fakeRecorder{})
	a.Prompt.Identity = strings.Repeat("s", 40)
	a.Prompt.Env = ""
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.jpg", MediaType: "image/jpeg", Width: 1500, Height: 750, Source: "a.jpg"}
	text := []common.Message{textMsg(common.RoleUser, strings.Repeat("u", 400))}
	images := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockImage, Images: []common.ImageRef{ref}}}},
		{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, Images: []common.ImageRef{ref}}}},
	}

	// No mark: the whole history.
	sess.History = text
	base := a.estimateTokens(sess)
	sess.History = append(append([]common.Message{}, text...), images...)
	if got := a.estimateTokens(sess); got != base+3000 {
		t.Errorf("no mark: got %d, want %d", got, base+3000)
	}

	// Mark: images added since the mark.
	sess.History = text
	a.markSize(sess, common.Usage{InputTokens: 500})
	sess.History = append(append([]common.Message{}, text...), images...)
	if got := a.estimateTokens(sess); got != 500+3000 {
		t.Errorf("mark: got %d, want %d", got, 500+3000)
	}
}

func TestCompact_BeforeTokensCountsImages(t *testing.T) {
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{Turns: [][]common.StreamEvent{events}}, fe)
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.jpg", MediaType: "image/jpeg", Width: 1500, Height: 750, Source: "a.jpg"}
	sess.History = chat("first", "reply", strings.Repeat("x", 40), "reply2", "third", "reply3", "fourth", "reply4")
	// The third message (summarized) gets an image.
	sess.History[2].Content = append(sess.History[2].Content, common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}})

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	ev, ok := fe.first(EventCompacted)
	if want := 40/4 + 6/4 + 1500; !ok || ev.CompactBefore != want {
		t.Errorf("CompactBefore = %d (found %v), want %d", ev.CompactBefore, ok, want)
	}
}

func TestTranscript_ImagePlaceholder(t *testing.T) {
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.png", MediaType: "image/png", Width: 10, Height: 10, Source: "/tmp/a.png"}
	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "see /tmp/a.png"},
			{Kind: common.BlockImage, Images: []common.ImageRef{ref}},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ResultText: "Image: /tmp/a.png (10x10)", Images: []common.ImageRef{ref}},
		}},
	}
	got := transcript(msgs)
	want := "[User]\nsee /tmp/a.png\n[image: a.png 10x10]\n\n" +
		"[Tool results]\n[Result: Image: /tmp/a.png (10x10)]\n[image: a.png 10x10]\n\n"
	if got != want {
		t.Errorf("transcript = %q, want %q", got, want)
	}
	if strings.Contains(got, "base64") || strings.Contains(got, "iVBOR") {
		t.Errorf("transcript has image data: %q", got)
	}
}

// TestSpawn_TaskImagePathStaysText checks that a subagent task stays text:
// an image path in it is not attached, the child reads it with the read tool.
func TestSpawn_TaskImagePathStaysText(t *testing.T) {
	home := t.TempDir()
	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	task := "describe " + src
	if _, _, err := a.Spawn(context.Background(), task, "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	children, err := session.ListChildren(home, home, "parent-sess")
	if err != nil || len(children) != 1 {
		t.Fatalf("ListChildren = %v, %v; want one child", children, err)
	}
	child, err := session.Load(children[0].Path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	checkImageBlocks(t, child.History[0].Content, task, child.ImageDir())
	if n := a.Frontend.(*fakeRecorder).count(EventUserImages); n != 0 {
		t.Errorf("EventUserImages count = %d, want 0", n)
	}
}

// TestCompact_ImageStretchAccepted checks that images count in the "summary
// not shorter" check: a few hundred characters may replace a short text with
// a large image.
func TestCompact_ImageStretchAccepted(t *testing.T) {
	summary := strings.Repeat("s", 300)
	events := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: summary},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{Turns: [][]common.StreamEvent{events}}, fe)
	ref := common.ImageRef{Path: "/s/x-images/0123456789abcdef.jpg", MediaType: "image/jpeg", Width: 1500, Height: 750, Source: "a.png"}
	sess.History = chat("first", "reply", "see a.png", "ok", "third", "reply3", "fourth", "reply4")
	sess.History[2].Content = append(sess.History[2].Content, common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}})

	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if n := fe.count(EventCompacted); n != 1 {
		t.Fatalf("EventCompacted count = %d, want 1 (notices %q)", n, fe.notices())
	}
	if got := sess.History[2].Content[0].Text; got != session.CompactSummaryPrefix+summary {
		t.Errorf("history[2] = %q, want the summary", got)
	}
}

func TestAddUserMessage_EmptyTextWithImage(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, w, tmp := newImageAgent(t, fe)
	src := filepath.Join(tmp, "a.png")
	imagetest.WritePNG(t, src, 10, 10)

	a.AddUserMessage(sess, UserInput{Images: prepare(t, src)})

	// No empty text block: the Anthropic API rejects one.
	blocks := sess.History[0].Content
	if len(blocks) != 1 || blocks[0].Kind != common.BlockImage {
		t.Fatalf("blocks = %+v, want one image block", blocks)
	}
	if saved := savedUserMessages(t, w, sess); len(saved) != 1 || len(saved[0]) != 1 || saved[0][0].Kind != common.BlockImage {
		t.Errorf("saved = %+v, want one image block", saved)
	}
}

func TestAddUserMessage_EmptyTextWithoutImageKeepsText(t *testing.T) {
	a, sess, _, _ := newImageAgent(t, &fakeRecorder{})

	a.AddUserMessage(sess, UserInput{})

	if blocks := sess.History[0].Content; len(blocks) != 1 || blocks[0].Kind != common.BlockText {
		t.Fatalf("blocks = %+v, want one text block", blocks)
	}
}

func TestAddUserMessage_NoImageDir(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, fe)
	sess.SetImageDir("")
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	text := "see " + src

	a.AddUserMessage(sess, UserInput{Text: text})

	if blocks := sess.History[0].Content; len(blocks) != 1 || blocks[0].Kind != common.BlockText || blocks[0].Text != text {
		t.Errorf("blocks = %+v, want the text only", blocks)
	}
	want := "Could not attach image " + src + ": no folder to save the image in"
	if notices := fe.notices(); len(notices) != 1 || notices[0] != want {
		t.Errorf("notices = %q, want %q", notices, want)
	}
	// Without the guard the copy was saved in the process folder.
	if stray, _ := filepath.Glob("*.png"); len(stray) != 0 {
		t.Errorf("image copies saved in the working folder: %v", stray)
		for _, p := range stray {
			_ = os.Remove(p)
		}
	}
}
