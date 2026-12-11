package image

import (
	"bufio"
	"bytes"
	"encoding/binary"
	stdimage "image"
	"image/color"
	"io"
)

// jpegOrientation reads the EXIF orientation (tag 0x0112) from the APP1 Exif
// segment of a JPEG. It returns 1 (upright) when the tag is missing, invalid
// or outside 1 to 8, and for anything it cannot parse.
func jpegOrientation(r io.Reader) int {
	br := bufio.NewReader(r)
	var soi [2]byte
	if _, err := io.ReadFull(br, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return 1
	}
	for {
		// Find the next marker: 0xFF followed by a non-0xFF, non-zero byte.
		b, err := br.ReadByte()
		if err != nil {
			return 1
		}
		if b != 0xFF {
			return 1
		}
		m, err := br.ReadByte()
		for err == nil && m == 0xFF {
			m, err = br.ReadByte()
		}
		if err != nil {
			return 1
		}
		switch {
		case m == 0xDA || m == 0xD9: // image data or end: no Exif after this
			return 1
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7): // markers without a length
			continue
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
			return 1
		}
		n := int(binary.BigEndian.Uint16(lenBuf[:])) - 2
		if n < 0 {
			return 1
		}
		if m != 0xE1 {
			if _, err := br.Discard(n); err != nil {
				return 1
			}
			continue
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(br, seg); err != nil {
			return 1
		}
		if o := exifOrientation(seg); o != 0 {
			return o
		}
	}
}

// exifOrientation returns the orientation (1 to 8) from the payload of an
// APP1 segment, or 0 when the segment is not Exif or has no valid tag.
func exifOrientation(seg []byte) int {
	tiff, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00"))
	if !ok || len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(tiff[2:]) != 42 {
		return 0
	}
	off := int(order.Uint32(tiff[4:]))
	if off < 8 || off+2 > len(tiff) {
		return 0
	}
	count := int(order.Uint16(tiff[off:]))
	for i := range count {
		e := off + 2 + i*12
		if e+12 > len(tiff) {
			return 0
		}
		if order.Uint16(tiff[e:]) != 0x0112 {
			continue
		}
		// The value is a SHORT stored in the first two bytes of the value field.
		if order.Uint16(tiff[e+2:]) != 3 || order.Uint32(tiff[e+4:]) != 1 {
			return 0
		}
		if v := int(order.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
			return v
		}
		return 0
	}
	return 0
}

// applyOrientation returns img turned upright for an EXIF orientation of 2 to
// 8. Orientation 1 returns img as it is.
func applyOrientation(img stdimage.Image, orientation int) stdimage.Image {
	if orientation < 2 || orientation > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := stdimage.NewRGBA(stdimage.Rect(0, 0, dw, dh))
	pixel := pixelReader(img)
	for y := range dh {
		for x := range dw {
			var sx, sy int
			switch orientation {
			case 2: // flip horizontal
				sx, sy = w-1-x, y
			case 3: // rotate 180
				sx, sy = w-1-x, h-1-y
			case 4: // flip vertical
				sx, sy = x, h-1-y
			case 5: // transpose
				sx, sy = y, x
			case 6: // rotate 90 clockwise
				sx, sy = y, h-1-x
			case 7: // transverse
				sx, sy = w-1-y, h-1-x
			case 8: // rotate 90 counterclockwise
				sx, sy = w-1-y, x
			}
			dst.SetRGBA(x, y, pixel(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// pixelReader returns a function that reads one pixel as RGBA. It reads the
// pixel data directly for RGBA and NRGBA images, which avoids allocating a
// color value per pixel.
func pixelReader(img stdimage.Image) func(x, y int) color.RGBA {
	switch m := img.(type) {
	case *stdimage.RGBA:
		return func(x, y int) color.RGBA {
			i := m.PixOffset(x, y)
			return color.RGBA{m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3]}
		}
	case *stdimage.NRGBA:
		return func(x, y int) color.RGBA {
			i := m.PixOffset(x, y)
			a := uint32(m.Pix[i+3])
			return color.RGBA{
				uint8(uint32(m.Pix[i]) * a / 255),
				uint8(uint32(m.Pix[i+1]) * a / 255),
				uint8(uint32(m.Pix[i+2]) * a / 255),
				uint8(a),
			}
		}
	}
	return func(x, y int) color.RGBA {
		return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	}
}
