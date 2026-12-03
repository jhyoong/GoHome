package tui

import (
	"strings"
	"testing"
)

// The approval prompt has five options, so the help must name 1-5.
func TestHelpNamesAllApprovalOptions(t *testing.T) {
	text := strings.Join(helpLines, "\n")
	if !strings.Contains(text, "1-5           Pick an option") {
		t.Error("help does not list keys 1-5 for the approval options")
	}
}
