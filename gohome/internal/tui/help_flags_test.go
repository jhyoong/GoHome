package tui

import (
	"strings"
	"testing"
)

func TestHelpLinesListHeadlessFlags(t *testing.T) {
	text := strings.Join(helpLines, "\n")
	for _, want := range []string{"--approve", "--silent", "--image"} {
		if !strings.Contains(text, want) {
			t.Errorf("help lacks %s", want)
		}
	}
	if strings.Contains(text, "needs --yolo") {
		t.Error("help still says --prompt needs --yolo")
	}
}
