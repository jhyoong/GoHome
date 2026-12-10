package common

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageRefLabel(t *testing.T) {
	r := ImageRef{Source: "/a/shot.png", Width: 1200, Height: 800}
	if got, want := r.Label(), "[image: shot.png 1200x800]"; got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
	r.OrigWidth, r.OrigHeight = 3024, 1964
	want := "[image: shot.png 1200x800] (resized from 3024x1964)"
	if got := r.Label(); got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
}

func TestImageRefTokens(t *testing.T) {
	if got := (ImageRef{Width: 1500, Height: 750}).Tokens(); got != 1500 {
		t.Errorf("Tokens() = %d, want 1500", got)
	}
}

func TestImageRefBase64(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(p, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := (ImageRef{Path: p}).Base64()
	if err != nil || got != "AQID" {
		t.Errorf("Base64() = %q, %v; want AQID", got, err)
	}
	if _, err := (ImageRef{Path: filepath.Join(t.TempDir(), "missing.png")}).Base64(); err == nil {
		t.Error("Base64() on a missing path returned no error")
	}
}

func TestBlockImageJSON(t *testing.T) {
	b := Block{Kind: BlockImage, Image: &ImageRef{Path: "/x/a.png", MediaType: "image/png", Width: 1, Height: 1}}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, `"path"`) || strings.Contains(s, `"data"`) {
		t.Errorf("unexpected JSON: %s", s)
	}
}
