// Package clipboard reads files and images, and writes text.
package clipboard

import "errors"

const DirName = "clipboard"

type Content struct {
	Files []string
	PNG   []byte
}

var (
	ErrEmpty     = errors.New("no image or file in clipboard")
	ErrNoTool    = errors.New("clipboard tool not found")
	ErrNoDisplay = errors.New("no clipboard on this machine")
)
