package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionString(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "bad300a215ae90a998f0549a560954045b83968e"}
	clean := debug.BuildSetting{Key: "vcs.modified", Value: "false"}
	dirty := debug.BuildSetting{Key: "vcs.modified", Value: "true"}

	tests := []struct {
		name     string
		settings []debug.BuildSetting
		want     string
	}{
		{"no vcs info", nil, "gohome dev"},
		{"clean commit", []debug.BuildSetting{rev, clean}, "gohome dev (bad300a)"},
		{"dirty commit", []debug.BuildSetting{rev, dirty}, "gohome dev (bad300a-dirty)"},
		{"short revision", []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}, "gohome dev (abc)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionString("dev", tt.settings); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
