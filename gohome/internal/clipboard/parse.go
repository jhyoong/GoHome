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
