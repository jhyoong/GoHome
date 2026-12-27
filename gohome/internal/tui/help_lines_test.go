package tui

import (
	"strings"
	"testing"
)

func TestHelpNamesKeysAndCommands(t *testing.T) {
	text := strings.Join(helpLines, "\n")
	for _, want := range []string{
		"1-5           Pick an option",
		"/<skill-name>",
		"Ctrl+Y        Copy selected entry to clipboard",
		"Ctrl+G        Open external editor",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("help does not list %q", want)
		}
	}
	if strings.Contains(text, "Ctrl+E        Open external editor") {
		t.Error("help still lists Ctrl+E for the external editor")
	}
}
