// Package image checks, resizes and saves copies of images that are sent to
// the model.
package image

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	stdimage "image"
	_ "image/gif" // register GIF decoder
	"image/jpeg"  // also registers the JPEG decoder
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register WebP decoder

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const (
	maxEdge      = 1568
	maxPixels    = 1_150_000
	maxFileBytes = 20 << 20
	// MaxSourcePixels is the largest pixel count accepted before decoding.
	MaxSourcePixels = 50_000_000
	jpegQuality     = 85
)

// PreparePaths makes each path absolute against the working directory and
// prepares it (see Prepare), so a file with a valid header and a corrupt body
// fails here. It returns the prepared images, or an error that names the
// first bad path as given.
func PreparePaths(paths []string) ([]Prepared, error) {
	var out []Prepared
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		var img Prepared
		if err == nil {
			img, err = Prepare(abs)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, img)
	}
	return out, nil
}

// Prepared is an image that was checked, shrunk and encoded, ready to be
// saved with Save. It holds the encoded copy, not the decoded pixels.
type Prepared struct {
	data []byte
	ext  string
	ref  common.ImageRef // every field but Path
}

// Source returns the path the image was prepared from.
func (p Prepared) Source() string { return p.ref.Source }

// Save saves the encoded copy in dir and returns its ref. The copy is named
// after a hash of its bytes, so the same image is saved once.
func (p Prepared) Save(dir string) (common.ImageRef, error) {
	dst, _, err := SaveByHash(dir, p.data, p.ext)
	if err != nil {
		return common.ImageRef{}, err
	}
	ref := p.ref
	ref.Path = dst
	return ref, nil
}

// decode opens src, checks it with checkFile, then decodes it. It returns the
// image, its format name and, for a JPEG, its EXIF orientation (1 otherwise).
func decode(src string) (img stdimage.Image, format string, orientation int, err error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, "", 0, err
	}
	defer func() { _ = f.Close() }()
	if err = checkFile(f); err != nil {
		return nil, "", 0, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, "", 0, err
	}
	img, format, err = stdimage.Decode(f)
	if err != nil {
		return nil, "", 0, fmt.Errorf("cannot decode image: %w", err)
	}
	orientation = 1
	if format == "jpeg" {
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, "", 0, err
		}
		orientation = jpegOrientation(f)
	}
	return img, format, orientation, nil
}

// checkFile checks the size, format and pixel count of f without decoding
// pixels.
func checkFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxFileBytes {
		return fmt.Errorf("file is %.1f MB, the limit is %d MB",
			float64(info.Size())/(1<<20), maxFileBytes>>20)
	}
	cfg, _, err := stdimage.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("not a supported image (PNG, JPEG, GIF or WebP): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return errors.New("image has no pixels")
	}
	if cfg.Width*cfg.Height > MaxSourcePixels {
		return fmt.Errorf("image is %dx%d (%.0f megapixels), the limit is %d megapixels",
			cfg.Width, cfg.Height, float64(cfg.Width)*float64(cfg.Height)/1e6, MaxSourcePixels/1_000_000)
	}
	return nil
}

// IsImage reports whether the file starts like a PNG, JPEG, GIF or WebP.
func IsImage(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(f, buf)
	switch http.DetectContentType(buf[:n]) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// Process checks src, shrinks it to the size limits, and saves the encoded
// copy in dir: Prepare, then Save.
func Process(src, dir string) (common.ImageRef, error) {
	p, err := Prepare(src)
	if err != nil {
		return common.ImageRef{}, err
	}
	return p.Save(dir)
}

// Prepare checks src, decodes it, shrinks it to the size limits, turns it
// upright and encodes the copy, without saving it.
func Prepare(src string) (Prepared, error) {
	img, format, orientation, err := decode(src)
	if err != nil {
		return Prepared{}, err
	}

	// Sizes below are of the upright image. For orientations 5 to 8 the
	// stored pixels have width and height swapped.
	b := img.Bounds()
	ow, oh := b.Dx(), b.Dy()
	if orientation >= 5 {
		ow, oh = oh, ow
	}
	nw, nh := fitSize(ow, oh)
	resized := nw != ow || nh != oh
	if resized {
		// Resize first, then turn the smaller image upright.
		rw, rh := nw, nh
		if orientation >= 5 {
			rw, rh = nh, nw
		}
		dst := stdimage.NewRGBA(stdimage.Rect(0, 0, rw, rh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		img = dst
	}
	// The copy is always re-encoded below, so it carries no orientation tag
	// and is not turned twice.
	img = applyOrientation(img, orientation)

	var buf bytes.Buffer
	mediaType, ext := "image/png", ".png"
	if format == "png" || format == "gif" || !isOpaque(img) {
		err = png.Encode(&buf, img)
	} else {
		mediaType, ext = "image/jpeg", ".jpg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
	}
	if err != nil {
		return Prepared{}, fmt.Errorf("cannot encode image: %w", err)
	}

	ref := common.ImageRef{MediaType: mediaType, Width: nw, Height: nh, Source: src}
	if resized {
		ref.OrigWidth, ref.OrigHeight = ow, oh
	}
	return Prepared{data: buf.Bytes(), ext: ext, ref: ref}, nil
}

func isOpaque(img stdimage.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

// fitSize returns the size after applying the edge and area limits. It never
// scales up.
func fitSize(w, h int) (int, int) {
	s := min(1, float64(maxEdge)/float64(max(w, h)))
	s = min(s, math.Sqrt(float64(maxPixels)/(float64(w)*float64(h))))
	if s >= 1 {
		return w, h
	}
	nw := max(1, int(math.Round(float64(w)*s)))
	nh := max(1, int(math.Round(float64(h)*s)))
	// Rounding up can push the area slightly over the limit.
	for nw*nh > maxPixels {
		if nw >= nh {
			nw--
		} else {
			nh--
		}
	}
	return nw, nh
}

// SaveByHash saves data in dir under the first 16 hex characters of its
// SHA-256 plus ext, through a temp file so a reader never sees half a file.
// An existing file with that name is reused, and existed reports it. An empty
// dir is refused, because the file would land in the working folder.
func SaveByHash(dir string, data []byte, ext string) (path string, existed bool, err error) {
	if dir == "" {
		return "", false, errors.New("no folder to save the image in")
	}
	sum := sha256.Sum256(data)
	path = filepath.Join(dir, hex.EncodeToString(sum[:])[:16]+ext)
	if _, err := os.Stat(path); err == nil {
		return path, true, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", false, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", false, err
	}
	if err := tmp.Close(); err != nil {
		return "", false, err
	}
	return path, false, os.Rename(tmp.Name(), path)
}
