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
	"image/draw"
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
	maxEdge         = 1568
	maxPixels       = 1_150_000
	maxFileBytes    = 20 << 20
	maxSourcePixels = 50_000_000
	jpegQuality     = 85
)

// CheckPaths makes each path absolute against the working directory and
// checks it with Check. It returns the absolute paths, or an error that names
// the first bad path as given.
func CheckPaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err == nil {
			err = Check(abs)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, abs)
	}
	return out, nil
}

// Check opens src and checks its size, format and pixel count without
// decoding pixels.
func Check(src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, _, _, err = check(f)
	return err
}

func check(f *os.File) (w, h int, format string, err error) {
	info, err := f.Stat()
	if err != nil {
		return 0, 0, "", err
	}
	if info.Size() > maxFileBytes {
		return 0, 0, "", fmt.Errorf("file is %.1f MB, the limit is %d MB",
			float64(info.Size())/(1<<20), maxFileBytes>>20)
	}
	cfg, format, err := stdimage.DecodeConfig(f)
	if err != nil {
		return 0, 0, "", fmt.Errorf("not a supported image (PNG, JPEG, GIF or WebP): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, "", errors.New("image has no pixels")
	}
	if cfg.Width*cfg.Height > maxSourcePixels {
		return 0, 0, "", fmt.Errorf("image is %dx%d (%.0f megapixels), the limit is %d megapixels",
			cfg.Width, cfg.Height, float64(cfg.Width)*float64(cfg.Height)/1e6, maxSourcePixels/1_000_000)
	}
	return cfg.Width, cfg.Height, format, nil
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
// copy in dir. The copy is named after a hash of its bytes, so the same image
// is saved once.
func Process(src, dir string) (common.ImageRef, error) {
	// Without a folder the copy would land in the working folder.
	if dir == "" {
		return common.ImageRef{}, errors.New("no image folder for this session")
	}
	f, err := os.Open(src)
	if err != nil {
		return common.ImageRef{}, err
	}
	defer func() { _ = f.Close() }()
	if _, _, _, err = check(f); err != nil {
		return common.ImageRef{}, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return common.ImageRef{}, err
	}
	img, format, err := stdimage.Decode(f)
	if err != nil {
		return common.ImageRef{}, fmt.Errorf("cannot decode image: %w", err)
	}

	b := img.Bounds()
	ow, oh := b.Dx(), b.Dy()
	nw, nh := fitSize(ow, oh)
	if nw != ow || nh != oh {
		dst := stdimage.NewRGBA(stdimage.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}

	var buf bytes.Buffer
	mediaType, ext := "image/png", ".png"
	if format == "png" || format == "gif" || !isOpaque(img) {
		err = png.Encode(&buf, img)
	} else {
		mediaType, ext = "image/jpeg", ".jpg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
	}
	if err != nil {
		return common.ImageRef{}, fmt.Errorf("cannot encode image: %w", err)
	}

	sum := sha256.Sum256(buf.Bytes())
	dst := filepath.Join(dir, hex.EncodeToString(sum[:])[:16]+ext)
	if err := save(dst, buf.Bytes()); err != nil {
		return common.ImageRef{}, err
	}

	ref := common.ImageRef{Path: dst, MediaType: mediaType, Width: nw, Height: nh, Source: src}
	if nw != ow || nh != oh {
		ref.OrigWidth, ref.OrigHeight = ow, oh
	}
	return ref, nil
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
	s := math.Min(1, float64(maxEdge)/float64(max(w, h)))
	s = math.Min(s, math.Sqrt(float64(maxPixels)/(float64(w)*float64(h))))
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

// save writes data to path through a temp file. An existing file is reused.
func save(path string, data []byte) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
