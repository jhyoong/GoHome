package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
)

type EditTool struct{}

func (EditTool) Name() string { return "edit" }

func (EditTool) Description() string {
	return "Perform an exact string replacement in a file. " +
		"old_string must match exactly once unless replace_all is true. " +
		"Returns an error if there is no match or if old_string is not unique."
}

var editSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path":        {"type": "string",  "description": "Path of the file to edit. A relative path is relative to the current working directory."},
    "old_string":  {"type": "string",  "description": "Exact text to replace"},
    "new_string":  {"type": "string",  "description": "Replacement text"},
    "replace_all": {"type": "boolean", "description": "Replace every occurrence (default false)"}
  },
  "required": ["path", "old_string", "new_string"]
}`)

func (EditTool) InputSchema() json.RawMessage { return editSchema }

type editInput struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

func (et EditTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	var inp editInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return Result{IsError: true, Content: "edit: invalid input: " + err.Error()}, nil
	}
	inp.Path = ResolvePath(ctx, inp.Path)

	if inp.OldString == "" {
		return Result{IsError: true, Content: "edit: old_string must not be empty; use the write tool to create or overwrite a file"}, nil
	}

	if s := SessionFrom(ctx); s != nil {
		if !s.HasRead(inp.Path) {
			return Result{IsError: true, Content: "edit: file must be read first"}, nil
		}
		if s.ChangedSinceRead(inp.Path) {
			return Result{IsError: true, Content: fmt.Sprintf("edit: %q changed since it was read; read it again before editing", inp.Path)}, nil
		}
	}

	data, err := ReadForEdit(inp.Path)
	if err != nil {
		return Result{IsError: true, Content: fmt.Sprintf("edit: cannot read %q: %v", inp.Path, err)}, nil
	}

	content := string(data)
	oldStr, newStr, count := MatchEdit(content, inp.OldString, inp.NewString)

	if count == 0 {
		return Result{IsError: true, Content: fmt.Sprintf("edit: no match for old_string in %q", inp.Path)}, nil
	}

	replaceAll := inp.ReplaceAll
	if count > 1 && !replaceAll {
		return Result{
			IsError: true,
			Content: fmt.Sprintf("edit: old_string is not unique in %q (%d occurrences); use replace_all to replace all", inp.Path, count),
		}, nil
	}

	updated := strings.ReplaceAll(content, oldStr, newStr)

	if err := writeFileAtomic(inp.Path, []byte(updated)); err != nil {
		return Result{IsError: true, Content: fmt.Sprintf("edit: cannot write %q: %v", inp.Path, err)}, nil
	}
	if s := SessionFrom(ctx); s != nil {
		s.MarkRead(inp.Path)
	}

	return Result{Content: fmt.Sprintf("edit: replaced %d occurrence(s) in %q", count, inp.Path)}, nil
}

const maxEditFileBytes = 10 << 20

var (
	errEditFileTooLarge   = fmt.Errorf("the file is larger than %d MB; use the shell tool to change it", maxEditFileBytes>>20)
	errEditFileNotRegular = errors.New("not a regular file; use the shell tool to change it")
)

func ReadForEdit(path string) ([]byte, error) {
	if err := checkEditFile(os.Stat(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if err := checkEditFile(f.Stat()); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxEditFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxEditFileBytes {
		return nil, errEditFileTooLarge
	}
	return data, nil
}

func checkEditFile(info os.FileInfo, err error) error {
	switch {
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return errEditFileNotRegular
	case info.Size() > maxEditFileBytes:
		return errEditFileTooLarge
	}
	return nil
}

func toCRLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

func MatchEdit(content, oldStr, newStr string) (string, string, int) {
	if strings.Contains(content, "\r\n") && strings.Count(content, "\n") == strings.Count(content, "\r\n") {
		oldStr, newStr = toCRLF(oldStr), toCRLF(newStr)
		return oldStr, newStr, strings.Count(content, oldStr)
	}
	count := strings.Count(content, oldStr)
	if count == 0 && strings.Contains(content, "\r\n") &&
		strings.Contains(oldStr, "\n") && !strings.Contains(oldStr, "\r\n") {
		oldStr, newStr = toCRLF(oldStr), toCRLF(newStr)
		count = strings.Count(content, oldStr)
	}
	return oldStr, newStr, count
}
