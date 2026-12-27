package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"

	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

const (
	defaultReadLimit        = 2000
	maxReadLineRunes        = 2000
	maxReadOutputBytes      = skills.MaxBodyBytes
	readLineTruncatedMarker = " [line truncated]"
)

type ReadTool struct{}

func (ReadTool) Name() string { return "read" }

func (ReadTool) Description() string {
	return "Read a file and return its contents with 1-indexed line numbers. " +
		"Use offset (1-indexed starting line) and limit (max lines, default 2000) to page through large files. " +
		"Lines longer than 2000 characters are cut, and output stops at 100 KiB. A note gives the offset to continue from when lines are left. " +
		"Image files (PNG, JPEG, GIF, WebP) are returned as images; offset and limit do not apply."
}

var readSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path":   {"type": "string", "description": "Path of the file to read. A relative path is relative to the current working directory."},
    "offset": {"type": "integer", "description": "1-indexed starting line (default 1)"},
    "limit":  {"type": "integer", "description": "Maximum number of lines to return (default 2000)"}
  },
  "required": ["path"]
}`)

func (ReadTool) InputSchema() json.RawMessage { return readSchema }

type readInput struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset"`
	Limit  *int   `json:"limit"`
}

func (rt ReadTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	var inp readInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return failf("read: invalid input: %v", err)
	}
	inp.Path = ResolvePath(ctx, inp.Path)

	f, err := openChecked(inp.Path, checkReadFile)
	if err != nil {
		return failf("read: cannot open %q: %v", inp.Path, err)
	}
	defer func() { _ = f.Close() }()

	if imgpkg.IsImage(inp.Path) {
		return readImage(ctx, inp.Path)
	}

	offset := 1
	if inp.Offset != nil && *inp.Offset > 0 {
		offset = *inp.Offset
	}
	limit := defaultReadLimit
	if inp.Limit != nil && *inp.Limit > 0 {
		limit = *inp.Limit
	}

	if s := SessionFrom(ctx); s != nil {
		s.MarkRead(inp.Path)
	}

	r := bufio.NewReader(f)
	var sb strings.Builder
	lineno := 0
	written := 0

	for written < limit {
		line, err := readLineCapped(r, lineno+1 >= offset)
		if err == io.EOF {
			break
		}
		if err != nil {
			return failf("read: error reading %q: %v", inp.Path, err)
		}
		lineno++
		if lineno < offset {
			continue
		}
		entry := fmt.Sprintf("%d\t%s\n", lineno, line)
		if written > 0 && sb.Len()+len(entry) > maxReadOutputBytes {
			last := lineno - 1
			fmt.Fprintf(&sb, "[output truncated at line %d; use offset=%d to continue]\n", last, last+1)
			break
		}
		sb.WriteString(entry)
		written++
	}
	if written == 0 && offset > 1 {
		return failf("read: offset %d is past the end of %q (number of lines: %d)", offset, inp.Path, lineno)
	}
	if written == limit {
		if _, err := r.Peek(1); err == nil {
			fmt.Fprintf(&sb, "[line limit (%d) reached; use offset=%d to continue]\n", limit, lineno+1)
		}
	}

	return Result{Content: sb.String()}, nil
}

func checkReadFile(info os.FileInfo, err error) error {
	switch {
	case err != nil:
		return err
	case info.IsDir():
		return errors.New("it is a directory, not a file")
	case !info.Mode().IsRegular():
		return errors.New("not a regular file")
	}
	return nil
}

func openChecked(path string, check func(os.FileInfo, error) error) (*os.File, error) {
	if err := check(os.Stat(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if err := check(f.Stat()); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func readImage(ctx context.Context, path string) (Result, error) {
	s := SessionFrom(ctx)
	if s == nil {
		return failf("read: cannot return image without a session")
	}
	ref, err := imgpkg.Process(path, s.ImageDir())
	if err != nil {
		return failf("read: cannot read image %s: %v", path, err)
	}
	s.MarkRead(path)
	size := fmt.Sprintf("%dx%d", ref.Width, ref.Height)
	if ref.Resized() {
		size += fmt.Sprintf(", resized from %dx%d", ref.OrigWidth, ref.OrigHeight)
	}
	return Result{Content: fmt.Sprintf("Image: %s (%s)", path, size), Images: []common.ImageRef{ref}}, nil
}

func readLineCapped(r *bufio.Reader, keep bool) (string, error) {
	const maxKeepBytes = maxReadLineRunes * utf8.UTFMax
	var buf []byte
	overflow := false
	got := false
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if err == io.EOF && got {
				break
			}
			return "", err
		}
		got = true
		if keep {
			room := maxKeepBytes + 1 - len(buf)
			if len(chunk) > room {
				chunk = chunk[:room]
				overflow = true
			}
			if room > 0 {
				buf = append(buf, chunk...)
			}
		}
		if !isPrefix {
			break
		}
	}
	if !keep {
		return "", nil
	}
	if !overflow && utf8.RuneCount(buf) <= maxReadLineRunes {
		return string(buf), nil
	}
	n, i := 0, 0
	for i < len(buf) && n < maxReadLineRunes {
		_, size := utf8.DecodeRune(buf[i:])
		i += size
		n++
	}
	return string(buf[:i]) + readLineTruncatedMarker, nil
}
