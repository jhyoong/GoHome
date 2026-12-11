//go:build darwin

// This file has a darwin tag because its tests drive osascript.

package clipboard

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
)

// TestReadIntegration overwrites the real clipboard, so it only runs when
// GOHOME_CLIPBOARD_TEST=1.
func TestReadIntegration(t *testing.T) {
	if os.Getenv("GOHOME_CLIPBOARD_TEST") != "1" {
		t.Skip("set GOHOME_CLIPBOARD_TEST=1 to run (overwrites the clipboard)")
	}
	// Resolve symlinks so the path matches what the pasteboard returns.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clip.png")
	if err := os.WriteFile(path, imagetest.PNG(t, 2, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Image data on the clipboard.
	set := `set the clipboard to (read (POSIX file "` + path + `") as «class PNGf»)`
	if out, err := exec.CommandContext(ctx, "osascript", "-e", set).CombinedOutput(); err != nil {
		t.Fatalf("set image: %v: %s", err, out)
	}
	got, err := Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 0 || len(got.PNG) == 0 {
		t.Fatalf("want PNG only, got %+v", got)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(got.PNG))
	if err != nil || cfg.Width != 2 || cfg.Height != 2 {
		t.Fatalf("PNG size: %+v, %v", cfg, err)
	}

	// A copied file (the Finder case) must win over its icon image.
	js := `ObjC.import("AppKit");
var pb = $.NSPasteboard.generalPasteboard;
pb.clearContents;
pb.writeObjects($([$.NSURL.fileURLWithPath("` + path + `")]));`
	if out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", js).CombinedOutput(); err != nil {
		t.Fatalf("set file: %v: %s", err, out)
	}
	got, err = Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PNG) != 0 || !reflect.DeepEqual(got.Files, []string{path}) {
		t.Fatalf("want Files [%s], got %+v", path, got)
	}
}
