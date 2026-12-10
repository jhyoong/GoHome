package common

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// Name is the path the user or model gave, or the copy's path when that is
// not known.
func (r ImageRef) Name() string {
	if r.Source == "" {
		return r.Path
	}
	return r.Source
}

// MissingText is the text sent in place of the image when its saved copy is
// gone.
func (r ImageRef) MissingText() string {
	return "[image missing: " + r.Path + "]"
}

// placeholder is the text sent in place of the image when images are not sent.
func (r ImageRef) placeholder() string {
	return "[image not sent: " + r.Name() + "]"
}

// HasImages reports whether any message holds an image, in a user message or
// a tool result.
func HasImages(msgs []Message) bool {
	for _, m := range msgs {
		if slices.ContainsFunc(m.Content, hasImages) {
			return true
		}
	}
	return false
}

func hasImages(b Block) bool { return len(b.Images) > 0 }

// WithoutImages returns msgs with every image replaced by the text
// "[image not sent: <source>]". A user image becomes a text block; a tool
// result keeps its text and gets one placeholder line per image. Messages
// without images are shared with msgs; changed messages are new copies, so
// msgs is never changed.
func WithoutImages(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	copy(out, msgs)
	for i, m := range out {
		if !slices.ContainsFunc(m.Content, hasImages) {
			continue
		}
		blocks := make([]Block, 0, len(m.Content))
		for _, b := range m.Content {
			switch {
			case !hasImages(b):
				blocks = append(blocks, b)
			case b.Kind == BlockImage:
				for _, r := range b.Images {
					blocks = append(blocks, Block{Kind: BlockText, Text: r.placeholder()})
				}
			default:
				lines := make([]string, 0, len(b.Images)+1)
				if b.ResultText != "" {
					lines = append(lines, b.ResultText)
				}
				for _, r := range b.Images {
					lines = append(lines, r.placeholder())
				}
				b.ResultText = strings.Join(lines, "\n")
				b.Images = nil
				blocks = append(blocks, b)
			}
		}
		out[i].Content = blocks
	}
	return out
}
