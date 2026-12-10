package clipboard

import (
	"net/url"
	"strings"
)

const (
	typeURIList = "text/uri-list"
	typePNG     = "image/png"
)

// pickType chooses which clipboard type to read. Copied files come before
// image data. It returns "" when neither is offered.
func pickType(types []string) string {
	var hasPNG bool
	for _, t := range types {
		switch strings.TrimSpace(t) {
		case typeURIList:
			return typeURIList
		case typePNG:
			hasPNG = true
		}
	}
	if hasPNG {
		return typePNG
	}
	return ""
}

// fallbackType chooses the type to read when the text/uri-list that
// pickType chose held no local file paths: image/png if it is offered,
// else "".
func fallbackType(types []string) string {
	for _, t := range types {
		if strings.TrimSpace(t) == typePNG {
			return typePNG
		}
	}
	return ""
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
