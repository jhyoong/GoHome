package tui

import (
	"slices"
	"testing"
)

func TestEditorCmdSplitsArguments(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "code --wait")
	c := editorCmd("/tmp/x.md")
	want := []string{"code", "--wait", "/tmp/x.md"}
	if !slices.Equal(c.Args, want) {
		t.Errorf("Args = %q, want %q", c.Args, want)
	}
}

func TestEditorCmdVisualWins(t *testing.T) {
	t.Setenv("VISUAL", "emacs -nw")
	t.Setenv("EDITOR", "nano")
	c := editorCmd("f")
	want := []string{"emacs", "-nw", "f"}
	if !slices.Equal(c.Args, want) {
		t.Errorf("Args = %q, want %q", c.Args, want)
	}
}
