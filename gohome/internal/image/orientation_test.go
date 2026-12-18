package image

import (
	"bytes"
	"encoding/binary"
	stdimage "image"
	"image/color"
	"os"
	"testing"
)

var (
	cRed    = color.RGBA{255, 0, 0, 255}
	cGreen  = color.RGBA{0, 255, 0, 255}
	cBlue   = color.RGBA{0, 0, 255, 255}
	cYellow = color.RGBA{255, 255, 0, 255}
)

// quadrants returns a w x h image with a red top left, green top right, blue
// bottom left and yellow bottom right quarter.
func quadrants(w, h int) *stdimage.RGBA {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.RGBA
			switch {
			case x < w/2 && y < h/2:
				c = cRed
			case x >= w/2 && y < h/2:
				c = cGreen
			case x < w/2:
				c = cBlue
			default:
				c = cYellow
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// exifSegment returns an APP1 Exif segment with the orientation tag.
func exifSegment(order binary.ByteOrder, orientation uint16) []byte {
	var tiff bytes.Buffer
	if order == binary.BigEndian {
		tiff.WriteString("MM")
	} else {
		tiff.WriteString("II")
	}
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8))
	_ = binary.Write(&tiff, order, uint16(1)) // one entry
	_ = binary.Write(&tiff, order, uint16(0x0112))
	_ = binary.Write(&tiff, order, uint16(3)) // SHORT
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, orientation)
	_ = binary.Write(&tiff, order, uint16(0))
	_ = binary.Write(&tiff, order, uint32(0)) // no next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// withSegment inserts seg right after the SOI marker of a JPEG.
func withSegment(jpg, seg []byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func closeTo(a, b color.RGBA) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) < 60 && d(a.G, b.G) < 60 && d(a.B, b.B) < 60
}

// corners decodes the file and returns its size and the colors near the four
// corners (top left, top right, bottom left, bottom right).
func corners(t *testing.T, path string) (w, h int, got [4]color.RGBA) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := stdimage.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	at := func(x, y int) color.RGBA {
		return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	}
	m := 4
	return w, h, [4]color.RGBA{at(m, m), at(w-1-m, m), at(m, h-1-m), at(w-1-m, h-1-m)}
}

func TestProcess_AppliesExifOrientation(t *testing.T) {
	tests := []struct {
		orientation uint16
		swapped     bool
		want        [4]color.RGBA // top left, top right, bottom left, bottom right
	}{
		{1, false, [4]color.RGBA{cRed, cGreen, cBlue, cYellow}},
		{2, false, [4]color.RGBA{cGreen, cRed, cYellow, cBlue}},
		{3, false, [4]color.RGBA{cYellow, cBlue, cGreen, cRed}},
		{4, false, [4]color.RGBA{cBlue, cYellow, cRed, cGreen}},
		{5, true, [4]color.RGBA{cRed, cBlue, cGreen, cYellow}},
		{6, true, [4]color.RGBA{cBlue, cRed, cYellow, cGreen}},
		{7, true, [4]color.RGBA{cYellow, cGreen, cBlue, cRed}},
		{8, true, [4]color.RGBA{cGreen, cYellow, cRed, cBlue}},
	}
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, tt := range tests {
			jpg := withSegment(jpegBytes(t, quadrants(96, 64)), exifSegment(order, tt.orientation))
			src := writeFile(t, "o.jpg", jpg)
			ref, err := Process(src, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			wantW, wantH := 96, 64
			if tt.swapped {
				wantW, wantH = 64, 96
			}
			if ref.Width != wantW || ref.Height != wantH || ref.OrigWidth != 0 {
				t.Errorf("%v o=%d: ref size = %dx%d (orig %d), want %dx%d",
					order, tt.orientation, ref.Width, ref.Height, ref.OrigWidth, wantW, wantH)
			}
			w, h, got := corners(t, ref.Path)
			if w != wantW || h != wantH {
				t.Errorf("%v o=%d: saved size = %dx%d, want %dx%d", order, tt.orientation, w, h, wantW, wantH)
				continue
			}
			for i := range got {
				if !closeTo(got[i], tt.want[i]) {
					t.Errorf("%v o=%d: corner %d = %v, want %v", order, tt.orientation, i, got[i], tt.want[i])
				}
			}
		}
	}
}

func TestProcess_ExifOrientationBeforeResize(t *testing.T) {
	jpg := withSegment(jpegBytes(t, quadrants(2000, 1000)), exifSegment(binary.BigEndian, 6))
	ref, err := Process(writeFile(t, "big.jpg", jpg), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.Height <= ref.Width {
		t.Errorf("size = %dx%d, want a portrait image", ref.Width, ref.Height)
	}
	if ref.OrigWidth != 1000 || ref.OrigHeight != 2000 {
		t.Errorf("orig = %dx%d, want 1000x2000", ref.OrigWidth, ref.OrigHeight)
	}
	_, _, got := corners(t, ref.Path)
	if !closeTo(got[0], cBlue) || !closeTo(got[3], cGreen) {
		t.Errorf("corners = %v, want blue top left and green bottom right", got)
	}
}

// jfifSegment returns a JFIF APP0 segment, which cameras and editors often
// write before the Exif APP1 segment.
func jfifSegment() []byte {
	seg := []byte{0xFF, 0xE0, 0, 16}
	seg = append(seg, "JFIF\x00"...)
	return append(seg, 1, 1, 0, 0, 1, 0, 1, 0, 0) // version 1.1, no units, 1:1, no thumbnail
}

func TestProcess_ExifAfterJFIFSegment(t *testing.T) {
	segs := append(jfifSegment(), exifSegment(binary.BigEndian, 6)...)
	jpg := withSegment(jpegBytes(t, quadrants(96, 64)), segs)
	if got := jpegOrientation(bytes.NewReader(jpg)); got != 6 {
		t.Fatalf("orientation = %d, want 6", got)
	}
	ref, err := Process(writeFile(t, "j.jpg", jpg), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ref.Width != 64 || ref.Height != 96 {
		t.Errorf("size = %dx%d, want 64x96 (turned upright)", ref.Width, ref.Height)
	}
}

func TestProcess_BadExifIsIgnored(t *testing.T) {
	good := exifSegment(binary.LittleEndian, 6)
	truncated := append([]byte{}, good[:len(good)-12]...)
	binary.BigEndian.PutUint16(truncated[2:], uint16(len(truncated)-2))
	cases := map[string][]byte{
		"no exif":          nil,
		"orientation 9":    exifSegment(binary.LittleEndian, 9),
		"orientation 0":    exifSegment(binary.LittleEndian, 0),
		"truncated tiff":   truncated,
		"not exif payload": append([]byte{0xFF, 0xE1, 0, 8}, []byte("Foo\x00\x00\x00")...),
	}
	for name, seg := range cases {
		jpg := jpegBytes(t, quadrants(96, 64))
		if seg != nil {
			jpg = withSegment(jpg, seg)
		}
		ref, err := Process(writeFile(t, "b.jpg", jpg), t.TempDir())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if ref.Width != 96 || ref.Height != 64 {
			t.Errorf("%s: size = %dx%d, want 96x64", name, ref.Width, ref.Height)
		}
	}
}
