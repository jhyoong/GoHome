package tui

import (
	"os"
	"path/filepath"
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

func TestEditorCmdProgramPathWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Program Files")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(dir, "ed.exe")
	if err := os.WriteFile(prog, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", prog)
	c := editorCmd("f")
	want := []string{prog, "f"}
	if !slices.Equal(c.Args, want) {
		t.Errorf("Args = %q, want %q", c.Args, want)
	}
}
