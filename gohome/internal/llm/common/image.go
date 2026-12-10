package common

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

// ImageRef points to a saved copy of an image. The session file stores these
// fields only, never the image bytes.
type ImageRef struct {
	Path       string `json:"path"` // the saved copy
	MediaType  string `json:"mediaType"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	OrigWidth  int    `json:"origWidth,omitempty"`
	OrigHeight int    `json:"origHeight,omitempty"`
	Source     string `json:"source,omitempty"` // the path the user or model gave
}

// Label is the chat line for the image.
func (r ImageRef) Label() string {
	s := fmt.Sprintf("[image: %s %dx%d]", filepath.Base(r.Source), r.Width, r.Height)
	if r.Resized() {
		s += fmt.Sprintf(" (resized from %dx%d)", r.OrigWidth, r.OrigHeight)
	}
	return s
}

// Tokens estimates the token cost of the image.
func (r ImageRef) Tokens() int { return r.Width * r.Height / 750 }

// Resized reports whether the original size is known and differs from the
// final size.
func (r ImageRef) Resized() bool {
	return r.OrigWidth > 0 && r.OrigHeight > 0 &&
		(r.OrigWidth != r.Width || r.OrigHeight != r.Height)
}

// Base64 reads the saved copy and returns it as standard base64.
func (r ImageRef) Base64() (string, error) {
	data, err := os.ReadFile(r.Path)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
