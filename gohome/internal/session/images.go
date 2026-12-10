package session

import (
	"os"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// MissingImages returns the paths of image copies in history that do not
// exist on disk, in history order and without duplicates. It checks user
// image blocks and the images of tool results.
func MissingImages(history []common.Message) []string {
	var missing []string
	seen := map[string]bool{}
	check := func(ref common.ImageRef) {
		if ref.Path == "" || seen[ref.Path] {
			return
		}
		seen[ref.Path] = true
		if _, err := os.Stat(ref.Path); err != nil {
			missing = append(missing, ref.Path)
		}
	}
	for _, m := range history {
		for _, b := range m.Content {
			if b.Image != nil {
				check(*b.Image)
			}
			for _, ref := range b.Images {
				check(ref)
			}
		}
	}
	return missing
}
