package clipboard

import (
	"reflect"
	"testing"
)

// Copied files come before image data, whatever order the tool lists them in.
func TestOfferedTypes(t *testing.T) {
	cases := []struct {
		types []string
		want  []string
	}{
		{[]string{"image/png", "text/uri-list"}, []string{"text/uri-list", "image/png"}},
		{[]string{"TARGETS", "image/png"}, []string{"image/png"}},
		{[]string{"text/uri-list", "text/plain"}, []string{"text/uri-list"}},
		{[]string{"text/plain", "UTF8_STRING"}, nil},
	}
	for _, c := range cases {
		if got := offeredTypes(c.types); !reflect.DeepEqual(got, c.want) {
			t.Errorf("offeredTypes(%q) = %q, want %q", c.types, got, c.want)
		}
	}
}

func TestParseURIList(t *testing.T) {
	in := "# comment\r\nfile:///home/u/a%20b.png\r\nfile:///tmp/c.go\r\nhttps://x/y\r\n"
	want := []string{"/home/u/a b.png", "/tmp/c.go"}
	if got := parseURIList(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestIsEmptyClipboardErr(t *testing.T) {
	tests := []struct {
		stderr string
		want   bool
	}{
		{"Nothing is copied", true},
		{"No selection", true},
		{"Error: target TARGETS not available", true},
		{"Error: Can't open display", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isEmptyClipboardErr(tt.stderr); got != tt.want {
			t.Errorf("%q: got %v, want %v", tt.stderr, got, tt.want)
		}
	}
}
