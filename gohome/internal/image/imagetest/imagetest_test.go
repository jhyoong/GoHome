package imagetest

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPNG(t *testing.T) {
	cfg, err := png.DecodeConfig(bytes.NewReader(PNG(t, 3, 2)))
	if err != nil || cfg.Width != 3 || cfg.Height != 2 {
		t.Errorf("PNG(3, 2) decodes to %dx%d, %v", cfg.Width, cfg.Height, err)
	}
}

func TestWritePNG(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.png")
	WritePNG(t, p, 4, 5)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 4 || cfg.Height != 5 {
		t.Errorf("WritePNG(4, 5) wrote %dx%d, %v", cfg.Width, cfg.Height, err)
	}
}

// HugePNG has a valid header, so the size checks can read it, but no pixels.
func TestHugePNG(t *testing.T) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(HugePNG(10000, 9000)))
	if err != nil || format != "png" || cfg.Width != 10000 || cfg.Height != 9000 {
		t.Errorf("HugePNG(10000, 9000) header = %dx%d %q, %v", cfg.Width, cfg.Height, format, err)
	}
}
