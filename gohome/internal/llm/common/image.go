package common

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type ImageRef struct {
	Path       string `json:"path"`
	MediaType  string `json:"mediaType"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	OrigWidth  int    `json:"origWidth,omitempty"`
	OrigHeight int    `json:"origHeight,omitempty"`
	Source     string `json:"source,omitempty"`
}

func (r ImageRef) Label() string {
	s := fmt.Sprintf("[image: %s %dx%d]", filepath.Base(r.Source), r.Width, r.Height)
	if r.Resized() {
		s += fmt.Sprintf(" (resized from %dx%d)", r.OrigWidth, r.OrigHeight)
	}
	return s
}

func (r ImageRef) Tokens() int { return r.Width * r.Height / 750 }

func (r ImageRef) Resized() bool {
	return r.OrigWidth > 0 && r.OrigHeight > 0 &&
		(r.OrigWidth != r.Width || r.OrigHeight != r.Height)
}

func (r ImageRef) Data() ([]byte, error) {
	return os.ReadFile(r.Path)
}

func (r ImageRef) Name() string {
	if r.Source == "" {
		return r.Path
	}
	return r.Source
}

func (r ImageRef) MissingText() string {
	return "[image missing: " + r.Path + "]"
}

func (r ImageRef) placeholder() string {
	return "[image not sent: " + r.Name() + "]"
}

func HasImages(msgs []Message) bool {
	for _, m := range msgs {
		if slices.ContainsFunc(m.Content, hasImages) {
			return true
		}
	}
	return false
}

func hasImages(b Block) bool { return len(b.Images) > 0 }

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
