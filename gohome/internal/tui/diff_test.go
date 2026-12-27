package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func TestGenerateEditDiff(t *testing.T) {
	fileContent := "line1\nline2\nline3\nfunc Old() {\nline5\nline6\nline7\n"

	tests := []struct {
		name      string
		content   string
		oldStr    string
		newStr    string
		wantEmpty bool
	}{
		{
			name:    "simple single-line replacement",
			content: fileContent,
			oldStr:  "func Old() {",
			newStr:  "func New() {",
		},
		{
			name:    "multi-line replacement",
			content: fileContent,
			oldStr:  "func Old() {\nline5",
			newStr:  "func New() {\n    return nil",
		},
		{
			name:      "no match returns empty",
			content:   fileContent,
			oldStr:    "nonexistent",
			newStr:    "replacement",
			wantEmpty: true,
		},
		{
			name:    "match at start of file",
			content: fileContent,
			oldStr:  "line1",
			newStr:  "lineA",
		},
		{
			name:    "match at end of file",
			content: "line1\nline2\nline3\n",
			oldStr:  "line3",
			newStr:  "lineZ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diff := generateEditDiff(tt.content, tt.oldStr, tt.newStr)
			if tt.wantEmpty {
				if diff != "" {
					t.Errorf("expected empty diff, got:\n%s", diff)
				}
				return
			}
			if diff == "" {
				t.Error("expected non-empty diff")
			}
			t.Logf("diff output:\n%s", diff)
		})
	}
}

func TestGenerateEditDiffLineBreaks(t *testing.T) {
	const file = "a:\n    b\ne\nf\n"
	for _, c := range []struct {
		name, content, old, new string
		want                    []string
	}{
		{"both end with a break", file, "    b\n", "    c\n", []string{"1    a:", "2  -     b", "2  +     c", "3    e", "4    f"}},
		{"line removed", file, "    b\n", "", []string{"1    a:", "2  -     b", "3    e", "4    f"}},
		{"line added", file, "    b\n", "    b\n    c\n", []string{"1    a:", "2  -     b", "2  +     b", "3  +     c", "3    e", "4    f"}},
		{"next line joined", file, "    b\n", "    c", []string{"1    a:", "2  -     b", "3  - e", "2  +     ce", "4    f"}},
		{"break after a part removed", file, "b\n", "", []string{"1    a:", "2  - b", "3  - e", "2  + e", "4    f"}},
		{"last line", file, "f\n", "g\n", []string{"2        b", "3    e", "4  - f", "4  + g"}},
		{"last break removed", file, "f\n", "f", []string{"2        b", "3    e", "4  - f", "4  + f"}},
		{"empty line added after", file, "    b", "    b\n", []string{"1    a:", "2  -     b", "2  +     b", "3  + ", "3    e", "4    f"}},
		{"CRLF", "a\r\nb\r\nc\r\n", "b\r\n", "x\r\n", []string{"1    a", "2  - b", "2  + x", "3    c"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Split(generateEditDiff(c.content, c.old, c.new), "\n"); !slices.Equal(got, c.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestChatDiffUsesTheShellFolderBeforeTheEdit(t *testing.T) {
	sub := t.TempDir()
	path := filepath.Join(sub, "f.go")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("one\ntwo\n")
	msg := newAgentEvent("main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "edit", Dir: sub,
		InputJSON: `{"path":"f.go","old_string":"two","new_string":"2"}`})
	write("one\n2\n")

	m := sizedModel(80, 24)
	m.Update(msg)
	if got, want := lastEntry(t, m.mainSession()).DiffPreview, "1    one\n2  - two\n2  + 2"; got != want {
		t.Errorf("diff = %q, want %q", got, want)
	}
}

func TestAnswerWithin(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	if _, err := answerWithin(time.Millisecond, func() (int, error) { <-stuck; return 1, nil }); !errors.Is(err, errNoAnswer) {
		t.Errorf("stuck read: err = %v, want errNoAnswer", err)
	}
	if v, err := answerWithin(time.Minute, func() (int, error) { return 1, nil }); v != 1 || err != nil {
		t.Errorf("got %d, %v", v, err)
	}
}
