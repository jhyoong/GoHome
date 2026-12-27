package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const diffContextLines = 2

const fileReadLimit = time.Second

var errNoAnswer = errors.New("no answer from the file system")

func answerWithin[T any](limit time.Duration, read func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	got := make(chan answer, 1)
	go func() {
		v, err := read()
		got <- answer{v, err}
	}()
	select {
	case a := <-got:
		return a.v, a.err
	case <-time.After(limit):
		var none T
		return none, errNoAnswer
	}
}

type editDiffInput struct {
	Path      string `json:"path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

type fileState int

const (
	fileUnknown fileState = iota
	fileMissing
	fileExists
)

type targetFile struct {
	state   fileState
	diff    string
	matches int
}

func readTargetFile(tool string, input json.RawMessage, dir string) targetFile {
	var in editDiffInput
	if json.Unmarshal(input, &in) != nil || in.Path == "" {
		return targetFile{}
	}
	path := tools.ResolveIn(dir, in.Path)
	switch tool {
	case "edit":
		if in.OldString == "" {
			return targetFile{}
		}
		data, err := answerWithin(fileReadLimit, func() ([]byte, error) { return tools.ReadForEdit(path) })
		if err != nil {
			return targetFile{diff: generateEditDiff(in.OldString, in.OldString, in.NewString)}
		}
		oldStr, newStr, matches := tools.MatchEdit(string(data), in.OldString, in.NewString)
		return targetFile{diff: generateEditDiff(string(data), oldStr, newStr), matches: matches}
	case "write":
		_, err := answerWithin(fileReadLimit, func() (os.FileInfo, error) { return os.Stat(path) })
		switch {
		case err == nil:
			return targetFile{state: fileExists}
		case errors.Is(err, os.ErrNotExist):
			return targetFile{state: fileMissing}
		}
	}
	return targetFile{}
}

func trimCR(l string) string { return strings.TrimSuffix(l, "\r") }

func changedLines(before, oldStr, newStr, after string) (oldLines, newLines []string) {
	oldLines, newLines = strings.Split(oldStr, "\n"), strings.Split(newStr, "\n")
	if !strings.HasSuffix(oldStr, "\n") {
		return oldLines, newLines
	}
	o, n := len(oldLines)-1, len(newLines)-1
	lineRemoved := newStr == "" && (before == "" || strings.HasSuffix(before, "\n"))
	if after == "" || lineRemoved || strings.HasSuffix(newStr, "\n") {
		if newLines[n] == "" {
			newLines = newLines[:n]
		}
		return oldLines[:o], newLines
	}
	joined, _, _ := strings.Cut(after, "\n")
	oldLines[o] += joined
	newLines[n] += joined
	return oldLines, newLines
}

func generateEditDiff(fileContent, oldStr, newStr string) string {
	before, after, found := strings.Cut(fileContent, oldStr)
	if !found {
		return ""
	}

	fileLines := strings.Split(strings.TrimSuffix(fileContent, "\n"), "\n")
	startLine := strings.Count(before, "\n")
	oldLines, newLines := changedLines(before, oldStr, newStr, after)

	ctxStart := max(startLine-diffContextLines, 0)
	afterLine := startLine + len(oldLines)
	ctxEnd := min(afterLine+diffContextLines, len(fileLines))
	numWidth := len(fmt.Sprint(ctxEnd))

	var rows []string
	add := func(line int, mark, text string) {
		rows = append(rows, fmt.Sprintf("%*d  %s %s", numWidth, line+1, mark, trimCR(text)))
	}
	for i := ctxStart; i < startLine; i++ {
		add(i, " ", fileLines[i])
	}
	for j, l := range oldLines {
		add(startLine+j, "-", l)
	}
	for j, l := range newLines {
		add(startLine+j, "+", l)
	}
	for i := afterLine; i < ctxEnd; i++ {
		add(i, " ", fileLines[i])
	}
	return strings.Join(rows, "\n")
}
