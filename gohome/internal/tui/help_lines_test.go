package tui

import (
	"strings"
	"testing"
)

func TestHelpNamesAllApprovalOptions(t *testing.T) {
	text := strings.Join(helpLines, "\n")
	if !strings.Contains(text, "1-5           Pick an option") {
		t.Error("help does not list keys 1-5 for the approval options")
	}
}

func TestHelpNamesSkillCommand(t *testing.T) {
	if !strings.Contains(strings.Join(helpLines, "\n"), "/<skill-name>") {
		t.Error("help does not list /<skill-name>")
	}
}
