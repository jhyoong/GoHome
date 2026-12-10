// Package clipboard reads copied files or image data from the OS clipboard
// and saves pasted images in a folder under the gohome home.
package clipboard

import "errors"

// DirName is the folder, inside the gohome home, that holds pasted images.
const DirName = "clipboard"

// Content is what the clipboard holds. Exactly one field is set.
type Content struct {
	// Files are absolute paths of copied files.
	Files []string
	// PNG is image data, encoded as PNG.
	PNG []byte
}

var (
	// ErrEmpty means the clipboard holds no files and no image.
	ErrEmpty = errors.New("no image or file in clipboard")
	// ErrNoTool means a needed clipboard program is not installed.
	ErrNoTool = errors.New("clipboard tool not found")
	// ErrNoDisplay means there is no clipboard on this machine.
	ErrNoDisplay = errors.New("no clipboard on this machine")
)
