package tui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	gimage "github.com/jhyoong/GoHome/gohome/internal/image"
)

// clipPNG returns a small encoded PNG.
func clipPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// clipModel returns a paste model whose reader returns c and err, and a
// pointer to the number of reads.
func clipModel(t *testing.T, c clip.Content, err error) (*Model, *int) {
	t.Helper()
	m := pasteModel()
	m.homeDir = t.TempDir()
	m.SetClipboardDir(filepath.Join(m.homeDir, ".gohome", "clipboard"))
	reads := new(int)
	m.SetClipboardReader(func(context.Context) (clip.Content, error) {
		*reads++
		return c, err
	})
	return m, reads
}

// runClipboard sends msg to m, runs the returned command and feeds its
// message back to Update.
func runClipboard(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	if cmd == nil {
		return
	}
	m.Update(cmd())
}

// keyPress returns the key press for "ctrl+v" or "alt+v".
func keyPress(s string) tea.KeyPressMsg {
	if s == "alt+v" {
		return tea.KeyPressMsg{Code: 'v', Mod: tea.ModAlt}
	}
	return tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
}

func TestClipboardKeyInsertsImagePath(t *testing.T) {
	m, _ := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
	runClipboard(m, keyPress("ctrl+v"))

	got := m.editor.Value()
	if len(got) == 0 || got[len(got)-1] != ' ' {
		t.Fatalf("editor value = %q, want a path and a trailing space", got)
	}
	short := got[:len(got)-1]
	if !strings.HasPrefix(short, "~"+string(filepath.Separator)) {
		t.Fatalf("path %q is not shortened", short)
	}
	if _, err := os.Stat(filepath.Join(m.homeDir, short[2:])); err != nil {
		t.Errorf("saved file missing: %v", err)
	}
}

func TestAltVAndEmptyPasteAlsoRead(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"alt+v":       keyPress("alt+v"),
		"empty paste": tea.PasteMsg{Content: ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, reads := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
			runClipboard(m, msg)
			if *reads != 1 || m.editor.Value() == "" {
				t.Errorf("reads = %d, editor = %q", *reads, m.editor.Value())
			}
		})
	}
}

func TestClipboardFilesQuotedAndFound(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "Screenshot 2026-12-10 at 07.43.36.png")
	b := filepath.Join(dir, "b.png")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, clipPNG(t), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := clipModel(t, clip.Content{Files: []string{a, b}}, nil)
	m.cwd = dir
	runClipboard(m, keyPress("ctrl+v"))

	if want := `"` + a + `" ` + b + " "; m.editor.Value() != want {
		t.Fatalf("editor value = %q, want %q", m.editor.Value(), want)
	}
	got := gimage.FindPaths(m.editor.Value(), m.cwd, m.homeDir)
	if !slices.Equal(got, []string{a, b}) {
		t.Errorf("FindPaths = %v, want [%s %s]", got, a, b)
	}
}

func TestClipboardSpacingMidWord(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.png")
	m, _ := clipModel(t, clip.Content{Files: []string{f}}, nil)
	m.editor.SetValue("look")
	runClipboard(m, keyPress("ctrl+v"))
	if want := "look " + f + " "; m.editor.Value() != want {
		t.Errorf("editor value = %q, want %q", m.editor.Value(), want)
	}

	m, _ = clipModel(t, clip.Content{Files: []string{f}}, nil)
	runClipboard(m, keyPress("ctrl+v"))
	if want := f + " "; m.editor.Value() != want {
		t.Errorf("empty editor value = %q, want %q", m.editor.Value(), want)
	}
}

func TestClipboardErrorsSetStatus(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{clip.ErrEmpty, "No image or file in clipboard"},
		{clip.ErrNoTool, "Clipboard needs wl-paste or xclip"},
		{clip.ErrNoDisplay, "No clipboard on this machine"},
		{errors.New("boom"), "Clipboard read failed: boom"},
	} {
		m, _ := clipModel(t, clip.Content{}, c.err)
		runClipboard(m, keyPress("ctrl+v"))
		if m.statusMsg != c.want {
			t.Errorf("err %v: status = %q, want %q", c.err, m.statusMsg, c.want)
		}
		if m.editor.Value() != "" {
			t.Errorf("err %v: editor = %q, want empty", c.err, m.editor.Value())
		}
	}
}

func TestClipboardSecondPressIgnored(t *testing.T) {
	m, reads := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
	_, first := m.Update(keyPress("ctrl+v"))
	_, second := m.Update(keyPress("ctrl+v"))
	if first == nil || second != nil {
		t.Fatalf("first nil = %v, second nil = %v", first == nil, second == nil)
	}
	m.Update(first())
	if *reads != 1 {
		t.Errorf("reads = %d, want 1", *reads)
	}
	// After the result, a new press works again.
	if _, cmd := m.Update(keyPress("ctrl+v")); cmd == nil {
		t.Error("press after the result returned nil")
	}
}

func TestClipboardNotReadInApprovalOrModal(t *testing.T) {
	approval := func(m *Model) {
		sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
	}
	help := func(m *Model) { m.openHelpOverlay() }
	for name, open := range map[string]func(*Model){"approval": approval, "help": help} {
		for _, msg := range []tea.Msg{keyPress("ctrl+v"), tea.PasteMsg{Content: ""}} {
			m, reads := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
			open(m)
			runClipboard(m, msg)
			if *reads != 0 {
				t.Errorf("%s with %T: reader ran", name, msg)
			}
		}
	}
}

func TestNonEmptyPasteUnchanged(t *testing.T) {
	m, reads := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
	runClipboard(m, tea.PasteMsg{Content: "x"})
	if *reads != 0 || m.editor.Value() != "x" {
		t.Errorf("reads = %d, editor = %q", *reads, m.editor.Value())
	}
}

func TestFormatPastePathsSingleQuotes(t *testing.T) {
	got := formatPastePaths([]string{`/h/a "b".png`, "/h/c.png"}, "/h")
	if want := `'~/a "b".png' ~/c.png`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestShortenPath(t *testing.T) {
	sep := string(filepath.Separator)
	home := sep + "home" + sep + "al"
	for _, c := range []struct {
		name, path, home, want string
	}{
		{"exact home", home, home, "~"},
		{"under home", home + sep + "x.png", home, "~" + sep + "x.png"},
		{"sibling with same prefix", sep + "home" + sep + "alice" + sep + "x.png", home, sep + "home" + sep + "alice" + sep + "x.png"},
		{"home with trailing separator", home + sep + ".gohome" + sep + "c.png", home + sep, "~" + sep + ".gohome" + sep + "c.png"},
		{"exact home with trailing separator", home, home + sep, "~"},
		{"root home", sep + ".gohome" + sep + "c.png", sep, sep + ".gohome" + sep + "c.png"},
		{"empty home", home + sep + "x.png", "", home + sep + "x.png"},
	} {
		if got := shortenPath(c.path, c.home); got != c.want {
			t.Errorf("%s: shortenPath(%q, %q) = %q, want %q", c.name, c.path, c.home, got, c.want)
		}
	}
}

// A home with a trailing separator still gives a path that phase 1 finds.
func TestFormatPastePathsTrailingSeparatorHome(t *testing.T) {
	home := t.TempDir()
	f := filepath.Join(home, "x.png")
	if err := os.WriteFile(f, clipPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	text := formatPastePaths([]string{f}, home+string(filepath.Separator))
	if got := gimage.FindPaths(text, t.TempDir(), home); !slices.Equal(got, []string{f}) {
		t.Errorf("FindPaths(%q) = %v, want [%s]", text, got, f)
	}
}

// With no clipboard folder set, an image is not saved in the working folder.
func TestClipboardImageNeedsFolder(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	m, _ := clipModel(t, clip.Content{PNG: clipPNG(t)}, nil)
	m.SetClipboardDir("")
	runClipboard(m, keyPress("ctrl+v"))

	if !strings.HasPrefix(m.statusMsg, "Clipboard read failed: ") {
		t.Errorf("status = %q, want a read failure", m.statusMsg)
	}
	if m.editor.Value() != "" {
		t.Errorf("editor = %q, want empty", m.editor.Value())
	}
	entries, err := os.ReadDir(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("working folder holds %d entries, want 0", len(entries))
	}
}
