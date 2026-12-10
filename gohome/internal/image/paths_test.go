package image

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestFindPaths(t *testing.T) {
	base := t.TempDir()
	for _, n := range []string{"a.png", "My Shot.png", "notes.txt", "x.jpg", "Up.PNG"} {
		if err := os.WriteFile(filepath.Join(base, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := filepath.Join(base, "a.png")
	shot := filepath.Join(base, "My Shot.png")
	tests := []struct {
		name, text string
		want       []string
		skipWin    bool
	}{
		{name: "plain", text: "look at a.png", want: []string{a}},
		{name: "trailing punctuation", text: "see a.png.", want: []string{a}},
		{name: "backslash", text: `My\ Shot.png`, want: []string{shot}, skipWin: true},
		{name: "single quotes", text: "'" + shot + "'", want: []string{shot}},
		{name: "double quotes", text: `"` + shot + `"`, want: []string{shot}},
		{name: "file url", text: "file://" + filepath.ToSlash(filepath.Join(base, "My%20Shot.png")), want: []string{shot}, skipWin: true},
		{name: "home", text: "~/x.jpg", want: []string{filepath.Join(base, "x.jpg")}},
		{name: "none", text: "notes.txt missing.png", want: nil},
		{name: "duplicates", text: "a.png a.png", want: []string{a}},
		{name: "upper case ext", text: "Up.PNG", want: []string{filepath.Join(base, "Up.PNG")}},
		{name: "apostrophe", text: "what's in a.png", want: []string{a}},
		{name: "contraction", text: "don't miss a.png, ok", want: []string{a}},
		{name: "unclosed quote", text: "'unclosed a.png", want: []string{a}},
		{name: "parens", text: "(see a.png)", want: []string{a}},
		{name: "order", text: "x.jpg a.png", want: []string{filepath.Join(base, "x.jpg"), a}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipWin && runtime.GOOS == "windows" {
				t.Skip("not on Windows")
			}
			got := FindPaths(tt.text, base, base)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
