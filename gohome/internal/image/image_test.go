package image

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	stdimage "image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func opaqueRGBA(w, h int) *stdimage.RGBA {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	return img
}

func pngBytes(t *testing.T, img stdimage.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegBytes(t *testing.T, img stdimage.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestProcess_SmallPNGKeepsSize(t *testing.T) {
	src := writeFile(t, "a.png", pngBytes(t, opaqueRGBA(100, 50)))
	dir := filepath.Join(t.TempDir(), "imgs")
	ref, err := Process(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Width != 100 || ref.Height != 50 || ref.OrigWidth != 0 || ref.OrigHeight != 0 {
		t.Fatalf("bad ref: %+v", ref)
	}
	if ref.MediaType != "image/png" || ref.Source != src {
		t.Fatalf("bad ref: %+v", ref)
	}
	if _, err := os.Stat(ref.Path); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(ref.Path) != dir {
		t.Fatalf("copy not in dir: %s", ref.Path)
	}
}

func TestProcess_ResizesLongEdge(t *testing.T) {
	src := writeFile(t, "a.jpg", jpegBytes(t, opaqueRGBA(3136, 1000)))
	ref, err := Process(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.Width != 1568 || ref.Height != 500 || ref.OrigWidth != 3136 || ref.OrigHeight != 1000 {
		t.Fatalf("bad ref: %+v", ref)
	}
	if ref.MediaType != "image/jpeg" {
		t.Fatalf("media type %s", ref.MediaType)
	}
}

func TestProcess_ResizesByArea(t *testing.T) {
	src := writeFile(t, "a.jpg", jpegBytes(t, opaqueRGBA(1500, 1500)))
	ref, err := Process(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.Width*ref.Height > maxPixels || ref.Width != ref.Height {
		t.Fatalf("bad ref: %+v", ref)
	}
	if ref.OrigWidth != 1500 || ref.OrigHeight != 1500 {
		t.Fatalf("bad orig: %+v", ref)
	}
}

func TestProcess_TransparentStaysPNG(t *testing.T) {
	img := opaqueRGBA(10, 10)
	img.Set(0, 0, color.RGBA{0, 0, 0, 0})
	src := writeFile(t, "a.png", pngBytes(t, img))
	ref, err := Process(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.MediaType != "image/png" {
		t.Fatalf("media type %s", ref.MediaType)
	}
}

func TestProcess_GIFFirstFrame(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for _, sz := range []int{20, 40} {
		g.Image = append(g.Image, stdimage.NewPaletted(stdimage.Rect(0, 0, sz, sz), pal))
		g.Delay = append(g.Delay, 1)
	}
	g.Config = stdimage.Config{ColorModel: pal, Width: 40, Height: 40}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	src := writeFile(t, "a.gif", b.Bytes())
	ref, err := Process(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.MediaType != "image/png" || ref.Width != 20 || ref.Height != 20 {
		t.Fatalf("bad ref: %+v", ref)
	}
}

// A lossless 1x1 WebP image.
const webp1x1 = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

func TestProcess_WebP(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(webp1x1)
	if err != nil {
		t.Fatal(err)
	}
	src := writeFile(t, "a.webp", data)
	ref, err := Process(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.Width != 1 || ref.Height != 1 {
		t.Fatalf("bad ref: %+v", ref)
	}
	if ref.MediaType != "image/jpeg" && ref.MediaType != "image/png" {
		t.Fatalf("media type %s", ref.MediaType)
	}
}

func TestProcess_SameImageOneCopy(t *testing.T) {
	src := writeFile(t, "a.png", pngBytes(t, opaqueRGBA(30, 30)))
	dir := t.TempDir()
	r1, err := Process(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := Process(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Path != r2.Path {
		t.Fatalf("paths differ: %s %s", r1.Path, r2.Path)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want 1 file, got %d", len(entries))
	}
}

func chunk(typ string, data []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
	body := append([]byte(typ), data...)
	b.Write(body)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(body))
	return b.Bytes()
}

func TestProcess_RejectsHugePixelCount(t *testing.T) {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 10000)
	binary.BigEndian.PutUint32(ihdr[4:], 10000)
	ihdr[8], ihdr[9] = 8, 2
	data := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", ihdr)...)
	src := writeFile(t, "big.png", data)
	_, err := Process(src, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "megapixels") {
		t.Fatalf("got %v", err)
	}
	if err := checkPath(src); err == nil || !strings.Contains(err.Error(), "megapixels") {
		t.Fatalf("check got %v", err)
	}
}

func TestProcess_RejectsLargeFile(t *testing.T) {
	src := writeFile(t, "big.png", make([]byte, maxFileBytes+1))
	_, err := Process(src, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "MB") {
		t.Fatalf("got %v", err)
	}
}

func TestProcess_NotAnImage(t *testing.T) {
	src := writeFile(t, "a.png", []byte("just text"))
	if _, err := Process(src, t.TempDir()); err == nil {
		t.Fatal("want error")
	}
	if err := checkPath(src); err == nil {
		t.Fatal("want check error")
	}
}

func TestCheck_OK(t *testing.T) {
	src := writeFile(t, "a.png", pngBytes(t, opaqueRGBA(5, 5)))
	if err := checkPath(src); err != nil {
		t.Fatal(err)
	}
}

func TestIsImage(t *testing.T) {
	if !IsImage(writeFile(t, "a.png", pngBytes(t, opaqueRGBA(2, 2)))) {
		t.Error("png should be an image")
	}
	if !IsImage(writeFile(t, "a.bin", jpegBytes(t, opaqueRGBA(8, 8)))) {
		t.Error("jpeg should be an image")
	}
	if IsImage(writeFile(t, "a.png", []byte("hello"))) {
		t.Error("text should not be an image")
	}
	if IsImage(filepath.Join(t.TempDir(), "missing.png")) {
		t.Error("missing file should not be an image")
	}
}
