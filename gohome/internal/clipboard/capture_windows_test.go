package clipboard

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

var captureName = flag.String("capture", "", "save the clipboard image formats as testdata/<name>.dib, .dibv5 and .png (see testdata/README.md)")

// TestCaptureSamples saves the image on the Windows clipboard as test
// samples. It runs only with -capture=<name>.
func TestCaptureSamples(t *testing.T) {
	name := *captureName
	if name == "" {
		t.Skip("set -capture=<name> to save clipboard samples, see testdata/README.md")
	}
	if !slices.Contains(dibSampleNames, name) {
		t.Fatalf("-capture=%q: want one of %v", name, dibSampleNames)
	}
	pngFormat, err := registerFormat("PNG")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := openClipboard(ctx); err != nil {
		t.Fatal(err)
	}
	defer closeClipboard()

	formats := []struct {
		format uint32
		ext    string
	}{
		{cfDIB, ".dib"},
		{cfDIBV5, ".dibv5"},
		{pngFormat, ".png"},
	}
	wrote := 0
	for _, f := range formats {
		if !hasFormat(f.format) {
			t.Logf("clipboard has no %s format", f.ext)
			continue
		}
		data, err := formatBytes(f.format)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("testdata", name+f.ext)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (%d bytes)", path, len(data))
		wrote++
	}
	if wrote == 0 {
		t.Fatal("clipboard holds no CF_DIB, CF_DIBV5 or PNG image")
	}
}
