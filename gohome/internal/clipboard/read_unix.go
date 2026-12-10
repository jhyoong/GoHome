//go:build !darwin && !windows

package clipboard

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// tool describes how to call one clipboard program.
type tool struct {
	name  string
	list  []string
	fetch func(typ string) []string
}

var (
	wlPaste = tool{
		name: "wl-paste",
		list: []string{"--list-types"},
		fetch: func(typ string) []string {
			return []string{"--no-newline", "--type", typ}
		},
	}
	xclip = tool{
		name: "xclip",
		list: []string{"-selection", "clipboard", "-t", "TARGETS", "-o"},
		fetch: func(typ string) []string {
			return []string{"-selection", "clipboard", "-t", typ, "-o"}
		},
	}
)

// Read returns copied files, or else PNG image data, using wl-paste on
// Wayland or xclip on X11.
func Read(ctx context.Context) (Content, error) {
	var t tool
	switch {
	case os.Getenv("WAYLAND_DISPLAY") != "":
		t = wlPaste
	case os.Getenv("DISPLAY") != "":
		t = xclip
	default:
		return Content{}, ErrNoDisplay
	}
	path, err := exec.LookPath(t.name)
	if err != nil {
		return Content{}, ErrNoTool
	}

	listed, stderr, err := run(ctx, path, t.list)
	if err != nil {
		if isEmptyClipboardErr(stderr) {
			return Content{}, ErrEmpty
		}
		return Content{}, err
	}
	types := strings.Fields(string(listed))
	typ := pickType(types)
	if typ == "" {
		return Content{}, ErrEmpty
	}
	data, _, err := run(ctx, path, t.fetch(typ))
	if err != nil {
		return Content{}, err
	}
	if typ == typeURIList {
		if files := parseURIList(string(data)); len(files) > 0 {
			return Content{Files: files}, nil
		}
		// No local file paths, for example only web links. Read the image
		// instead, if there is one.
		if typ = fallbackType(types); typ == "" {
			return Content{}, ErrEmpty
		}
		if data, _, err = run(ctx, path, t.fetch(typ)); err != nil {
			return Content{}, err
		}
	}
	if len(data) == 0 {
		return Content{}, ErrEmpty
	}
	return Content{PNG: data}, nil
}

// run runs one clipboard command and returns its output and trimmed stderr.
func run(ctx context.Context, path string, args []string) ([]byte, string, error) {
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = &buf
	out, err := cmd.Output()
	stderr := strings.TrimSpace(buf.String())
	if err != nil {
		if ctx.Err() != nil {
			return nil, stderr, ctx.Err()
		}
		if stderr != "" {
			return nil, stderr, fmt.Errorf("%s: %s", cmd.Args[0], stderr)
		}
		return nil, stderr, fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return out, stderr, nil
}
