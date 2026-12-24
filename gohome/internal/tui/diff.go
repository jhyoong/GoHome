package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const diffContextLines = 2

type editDiffInput struct {
	Path      string `json:"path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

// buildDiffPreview parses edit tool InputJSON, reads the target file, and
// returns a pre-formatted unified diff string. Returns "" on any failure.
func buildDiffPreview(inputJSON string) string {
	var inp editDiffInput
	if err := json.Unmarshal([]byte(inputJSON), &inp); err != nil {
		return ""
	}
	diff, _ := editDiff(inp)
	return diff
}

// editDiff is the diff of an edit call, and how many times the old text is in
// the file. The match is the one the edit tool makes. The diff is "" when there
// is none. When the file cannot be read, the diff has only the two texts, and
// the count is 0.
func editDiff(inp editDiffInput) (diff string, matches int) {
	if inp.Path == "" || inp.OldString == "" {
		return "", 0
	}
	data, err := os.ReadFile(inp.Path)
	if err != nil {
		return generateEditDiff(inp.OldString, inp.OldString, inp.NewString), 0
	}
	oldStr, newStr, matches := tools.MatchEdit(string(data), inp.OldString, inp.NewString)
	return generateEditDiff(string(data), oldStr, newStr), matches
}

// shownLine makes a line of a file safe to show. Control characters stay
// visible, because a prompt must not hide what is written. The "\r" of a CRLF
// line end is not shown.
func shownLine(l string) string {
	l, _ = showControls(strings.TrimSuffix(l, "\r"))
	return l
}

// generateEditDiff builds a unified diff with line numbers showing old_string
// replaced by new_string within fileContent. The lines are safe to show. Returns "" if old_string is not found.
func generateEditDiff(fileContent, oldStr, newStr string) string {
	idx := strings.Index(fileContent, oldStr)
	if idx < 0 {
		return ""
	}

	fileLines := strings.Split(fileContent, "\n")
	startLine := strings.Count(fileContent[:idx], "\n")

	oldLines := strings.Split(oldStr, "\n")
	newLines := strings.Split(newStr, "\n")

	ctxStart := max(startLine-diffContextLines, 0)
	ctxEnd := min(startLine+len(oldLines)+diffContextLines, len(fileLines))

	maxLineNum := ctxEnd
	numWidth := len(fmt.Sprintf("%d", maxLineNum))

	var sb strings.Builder

	for i := ctxStart; i < startLine; i++ {
		fmt.Fprintf(&sb, "%*d    %s\n", numWidth, i+1, shownLine(fileLines[i]))
	}

	for j, l := range oldLines {
		fmt.Fprintf(&sb, "%*d  - %s\n", numWidth, startLine+j+1, shownLine(l))
	}

	for j, l := range newLines {
		fmt.Fprintf(&sb, "%*d  + %s\n", numWidth, startLine+j+1, shownLine(l))
	}

	afterLine := startLine + len(oldLines)
	for i := afterLine; i < ctxEnd; i++ {
		fmt.Fprintf(&sb, "%*d    %s\n", numWidth, i+1, shownLine(fileLines[i]))
	}

	return strings.TrimRight(sb.String(), "\n")
}
