package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const diffContextLines = 2

type showFunc func(string) (out string, found bool)

type editDiffInput struct {
	Path      string `json:"path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

func buildDiffPreview(inputJSON string) string {
	var inp editDiffInput
	if err := json.Unmarshal([]byte(inputJSON), &inp); err != nil {
		return ""
	}
	diff, _ := editDiff(inp, showControls)
	return diff
}

func editDiff(inp editDiffInput, show showFunc) (diff string, matches int) {
	if inp.Path == "" || inp.OldString == "" {
		return "", 0
	}
	data, err := tools.ReadForEdit(inp.Path)
	if err != nil {
		return generateEditDiff(inp.OldString, inp.OldString, inp.NewString, show), 0
	}
	oldStr, newStr, matches := tools.MatchEdit(string(data), inp.OldString, inp.NewString)
	return generateEditDiff(string(data), oldStr, newStr, show), matches
}

func shownLine(l string, show showFunc) string {
	l, _ = show(strings.TrimSuffix(l, "\r"))
	return l
}

func generateEditDiff(fileContent, oldStr, newStr string, show showFunc) string {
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
		fmt.Fprintf(&sb, "%*d    %s\n", numWidth, i+1, shownLine(fileLines[i], show))
	}

	for j, l := range oldLines {
		fmt.Fprintf(&sb, "%*d  - %s\n", numWidth, startLine+j+1, shownLine(l, show))
	}

	for j, l := range newLines {
		fmt.Fprintf(&sb, "%*d  + %s\n", numWidth, startLine+j+1, shownLine(l, show))
	}

	afterLine := startLine + len(oldLines)
	for i := afterLine; i < ctxEnd; i++ {
		fmt.Fprintf(&sb, "%*d    %s\n", numWidth, i+1, shownLine(fileLines[i], show))
	}

	return strings.TrimRight(sb.String(), "\n")
}
