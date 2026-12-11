// Package imagetest makes PNG images for tests. Production code must not
// import it.
package imagetest

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"testing"
)

// PNG returns a blank w x h PNG.
func PNG(t testing.TB, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// WritePNG writes a blank w x h PNG to path.
func WritePNG(t testing.TB, path string, w, h int) {
	t.Helper()
	if err := os.WriteFile(path, PNG(t, w, h), 0o600); err != nil {
		t.Fatal(err)
	}
}

// HugePNG returns the signature and IHDR chunk of a w x h RGB PNG with no
// pixel data. The size checks read only the header, so this tests them
// without a large file.
func HugePNG(w, h int) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	body := append([]byte("IHDR"), ihdr...)
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(body)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(body))
	return b.Bytes()
}
