package clipboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/bits"
)

// maxDIBPixels is the same limit as maxSourcePixels in internal/image.
const maxDIBPixels = 50_000_000

const (
	biRGB       = 0
	biBitfields = 3
)

// dibToPNG converts a Windows clipboard DIB (a BMP without the 14-byte file
// header) to PNG bytes. It handles 40, 108 and 124 byte headers, 24 and 32
// bits per pixel, BI_RGB and BI_BITFIELDS.
func dibToPNG(dib []byte) ([]byte, error) {
	if len(dib) < 40 {
		return nil, errors.New("dib: data too short")
	}
	le := binary.LittleEndian
	hdrSize := int(le.Uint32(dib[0:]))
	if hdrSize != 40 && hdrSize != 108 && hdrSize != 124 {
		return nil, fmt.Errorf("dib: unsupported header size %d", hdrSize)
	}
	if len(dib) < hdrSize {
		return nil, errors.New("dib: data too short")
	}
	width := int(int32(le.Uint32(dib[4:])))
	rawH := int(int32(le.Uint32(dib[8:])))
	bpp := int(le.Uint16(dib[14:]))
	comp := le.Uint32(dib[16:])
	clrUsed := int(le.Uint32(dib[32:]))

	topDown := rawH < 0
	height := rawH
	if topDown {
		height = -rawH
	}
	if width <= 0 || height <= 0 {
		return nil, errors.New("dib: invalid size")
	}
	if int64(width)*int64(height) > maxDIBPixels {
		return nil, fmt.Errorf("dib: image too large (%dx%d)", width, height)
	}
	if bpp != 24 && bpp != 32 {
		return nil, fmt.Errorf("dib: unsupported bits per pixel %d", bpp)
	}
	if comp != biRGB && comp != biBitfields {
		return nil, fmt.Errorf("dib: unsupported compression %d", comp)
	}
	if bpp == 24 && comp != biRGB {
		return nil, errors.New("dib: 24-bit bitfields not supported")
	}

	bytesPP := bpp / 8
	stride := (width*bytesPP + 3) &^ 3
	pixBytes := int64(stride) * int64(height)

	// Default 32-bit layout is BGRA with the alpha byte last.
	rMask, gMask, bMask, aMask := uint32(0xFF0000), uint32(0xFF00), uint32(0xFF), uint32(0xFF000000)
	off := hdrSize
	if comp == biBitfields {
		if hdrSize == 40 {
			if len(dib) < 52 {
				return nil, errors.New("dib: data too short")
			}
			rMask, gMask, bMask = le.Uint32(dib[40:]), le.Uint32(dib[44:]), le.Uint32(dib[48:])
			aMask = 0
			off += 12
		} else {
			rMask, gMask, bMask, aMask = le.Uint32(dib[40:]), le.Uint32(dib[44:]), le.Uint32(dib[48:]), le.Uint32(dib[52:])
			// Windows also writes the three masks after a V4 or V5 header
			// when it builds CF_DIBV5 from a bitfields CF_DIB. Skip them when
			// they repeat the header's masks and there is room for them.
			if int64(len(dib)) >= int64(hdrSize)+12+int64(clrUsed)*4+pixBytes &&
				le.Uint32(dib[hdrSize:]) == rMask && le.Uint32(dib[hdrSize+4:]) == gMask && le.Uint32(dib[hdrSize+8:]) == bMask {
				off += 12
			}
		}
	}
	off += clrUsed * 4

	need := int64(off) + pixBytes
	if need > int64(len(dib)) {
		return nil, errors.New("dib: pixel data truncated")
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	anyAlpha := false
	for y := 0; y < height; y++ {
		srcY := y
		if !topDown {
			srcY = height - 1 - y
		}
		row := dib[off+srcY*stride:]
		for x := 0; x < width; x++ {
			var c color.NRGBA
			if bpp == 24 {
				p := row[x*3:]
				c = color.NRGBA{R: p[2], G: p[1], B: p[0], A: 255}
			} else {
				v := le.Uint32(row[x*4:])
				c = color.NRGBA{R: extract(v, rMask), G: extract(v, gMask), B: extract(v, bMask), A: 255}
				if aMask != 0 {
					c.A = extract(v, aMask)
					if c.A != 0 {
						anyAlpha = true
					}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// Many apps write 32-bit DIBs with every alpha byte 0. Treat those as opaque.
	if bpp == 32 && aMask != 0 && !anyAlpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("dib: encode png: %w", err)
	}
	return buf.Bytes(), nil
}

// extract returns the channel selected by mask, scaled to 8 bits.
func extract(v, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	shift := bits.TrailingZeros32(mask)
	n := bits.OnesCount32(mask >> shift)
	val := (v & mask) >> shift
	switch {
	case n == 8:
		return uint8(val)
	case n > 8:
		return uint8(val >> (n - 8))
	default:
		return uint8(val * 255 / (1<<n - 1))
	}
}
