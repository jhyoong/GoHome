package clipboard

import (
	"net/url"
	"slices"
	"strings"
)

const (
	typeURIList = "text/uri-list"
	typePNG     = "image/png"
)

// offeredTypes returns the clipboard types to read, in order: copied files
// first, then image data. Types the reader does not use are left out.
func offeredTypes(types []string) []string {
	var out []string
	for _, want := range []string{typeURIList, typePNG} {
		if slices.Contains(types, want) {
			out = append(out, want)
		}
	}
	return out
}

// parseURIList returns the local file paths in a text/uri-list value.
// Comment lines, other URL kinds and bad lines are skipped.
func parseURIList(s string) []string {
	var files []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || u.Path == "" {
			continue
		}
		files = append(files, u.Path)
	}
	return files
}

// isEmptyClipboardErr reports whether the stderr of a failed type listing
// means the clipboard is empty, not that the tool is broken.
func isEmptyClipboardErr(stderr string) bool {
	for _, m := range []string{"Nothing is copied", "No selection", "target TARGETS not available"} {
		if strings.Contains(stderr, m) {
			return true
		}
	}
	return false
}
