package clipboard

import (
	"reflect"
	"testing"
)

func TestPickTypeFilesFirst(t *testing.T) {
	got := pickType([]string{"image/png", "text/uri-list"})
	if got != "text/uri-list" {
		t.Fatalf("got %q", got)
	}
}

func TestPickTypeImage(t *testing.T) {
	got := pickType([]string{"TARGETS", "image/png"})
	if got != "image/png" {
		t.Fatalf("got %q", got)
	}
}

func TestPickTypeTextOnly(t *testing.T) {
	got := pickType([]string{"text/plain", "UTF8_STRING"})
	if got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestParseURIList(t *testing.T) {
	in := "# comment\r\nfile:///home/u/a%20b.png\r\nfile:///tmp/c.go\r\nhttps://x/y\r\n"
	want := []string{"/home/u/a b.png", "/tmp/c.go"}
	if got := parseURIList(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
