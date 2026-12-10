package clipboard

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseDarwinOutput(t *testing.T) {
	files, image, err := parseDarwinOutput("files\n/a/b.png\n/c d/e.go\n")
	if err != nil || image || !reflect.DeepEqual(files, []string{"/a/b.png", "/c d/e.go"}) {
		t.Fatalf("files: got %v %v %v", files, image, err)
	}
	files, image, err = parseDarwinOutput("image\n")
	if err != nil || !image || files != nil {
		t.Fatalf("image: got %v %v %v", files, image, err)
	}
	if _, _, err = parseDarwinOutput("empty\n"); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty: got %v", err)
	}
	for _, bad := range []string{"", "files\n", "nonsense\n"} {
		if _, _, err = parseDarwinOutput(bad); err == nil || errors.Is(err, ErrEmpty) {
			t.Fatalf("%q: want an error, got %v", bad, err)
		}
	}
}
