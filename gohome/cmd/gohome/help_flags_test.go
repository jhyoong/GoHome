package main

import (
	"flag"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestHelpOverlayListsEveryFlag(t *testing.T) {
	var want, got []string
	flag.VisitAll(func(f *flag.Flag) {
		if !strings.HasPrefix(f.Name, "test.") {
			want = append(want, f.Name)
		}
	})
	overlay := tui.NewHelpOverlay(nil)
	overlay.SetMaxH(1000)
	help := strings.Join(overlay.Render(0), "\n")
	for _, m := range regexp.MustCompile(`(?m)^  --(\S+)`).FindAllStringSubmatch(help, -1) {
		got = append(got, m[1])
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("help lists %q\nflags are %q", got, want)
	}
}
