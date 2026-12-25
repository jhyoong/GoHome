package session

import (
	"os"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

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
			for _, ref := range b.Images {
				check(ref)
			}
		}
	}
	return missing
}
