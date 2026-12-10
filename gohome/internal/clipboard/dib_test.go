package clipboard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

var dibSampleNames = []string{"snip", "printscreen", "alpha"}

// forEachDIB runs fn as a subtest for every sample file of name (.dib and
// .dibv5) that exists. It skips when neither exists.
func forEachDIB(t *testing.T, name string, fn func(t *testing.T, dib []byte)) {
	t.Helper()
	found := false
	for _, ext := range []string{".dib", ".dibv5"} {
		dib, err := os.ReadFile(filepath.Join("testdata", name+ext))
		if err != nil {
			continue
		}
		found = true
		t.Run(ext[1:], func(t *testing.T) { fn(t, dib) })
	}
	if !found {
		t.Skipf("missing testdata/%s.dib: capture it on Windows, see testdata/README.md", name)
	}
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	return img
}

func TestDIBSamples(t *testing.T) {
	for _, name := range dibSampleNames {
		t.Run(name, func(t *testing.T) {
			forEachDIB(t, name, func(t *testing.T, dib []byte) {
				out, err := dibToPNG(dib)
				if err != nil {
					t.Fatalf("dibToPNG: %v", err)
				}
				got := decodePNG(t, out)

				w := int(int32(uint32(dib[4]) | uint32(dib[5])<<8 | uint32(dib[6])<<16 | uint32(dib[7])<<24))
				h := int(int32(uint32(dib[8]) | uint32(dib[9])<<8 | uint32(dib[10])<<16 | uint32(dib[11])<<24))
				if h < 0 {
					h = -h
				}
				if b := got.Bounds(); b.Dx() != w || b.Dy() != h {
					t.Fatalf("size = %dx%d, want %dx%d", b.Dx(), b.Dy(), w, h)
				}

				refData, err := os.ReadFile(filepath.Join("testdata", name+".png"))
				if err != nil {
					return
				}
				ref := decodePNG(t, refData)
				if ref.Bounds() != got.Bounds() {
					t.Fatalf("reference bounds %v, got %v", ref.Bounds(), got.Bounds())
				}
				b := got.Bounds()
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						g := color.NRGBAModel.Convert(got.At(x, y)).(color.NRGBA)
						r := color.NRGBAModel.Convert(ref.At(x, y)).(color.NRGBA)
						if g != r {
							t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, g, r)
						}
					}
				}
			})
		})
	}
}

func TestDIBOpaqueWhenAlphaZero(t *testing.T) {
	for _, name := range []string{"snip", "printscreen"} {
		t.Run(name, func(t *testing.T) {
			forEachDIB(t, name, func(t *testing.T, dib []byte) {
				out, err := dibToPNG(dib)
				if err != nil {
					t.Fatalf("dibToPNG: %v", err)
				}
				got := decodePNG(t, out)
				b := got.Bounds()
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						if _, _, _, a := got.At(x, y).RGBA(); a == 0 {
							t.Fatalf("pixel (%d,%d) has alpha 0", x, y)
						}
					}
				}
			})
		})
	}
}

func TestDIBRejectsShortInput(t *testing.T) {
	for _, in := range [][]byte{nil, make([]byte, 10)} {
		if _, err := dibToPNG(in); err == nil {
			t.Errorf("dibToPNG(len %d) = nil error, want error", len(in))
		}
	}
}
