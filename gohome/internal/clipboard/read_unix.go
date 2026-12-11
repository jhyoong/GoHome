//go:build !darwin && !windows

package clipboard

import (
	"context"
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
	for _, typ := range offeredTypes(strings.Fields(string(listed))) {
		data, _, err := run(ctx, path, t.fetch(typ))
		if err != nil {
			return Content{}, err
		}
		if typ == typeURIList {
			if files := parseURIList(string(data)); len(files) > 0 {
				return Content{Files: files}, nil
			}
			// No local file paths, for example only web links: try the
			// image instead.
			continue
		}
		if len(data) > 0 {
			return Content{PNG: data}, nil
		}
	}
	return Content{}, ErrEmpty
}
