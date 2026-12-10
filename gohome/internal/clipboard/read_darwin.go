package clipboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// darwinScript reads the pasteboard. Copied files come first, then PNG data,
// then TIFF data converted to PNG. Image data is written to the file in argv[0].
const darwinScript = `
ObjC.import("AppKit");
function run(argv) {
  var pb = $.NSPasteboard.generalPasteboard;
  var opts = $.NSDictionary.dictionaryWithObjectForKey($(true), $.NSPasteboardURLReadingFileURLsOnlyKey);
  var urls = pb.readObjectsForClassesOptions($([$.NSURL]), opts);
  if (urls.count > 0) {
    var out = "files\n";
    for (var i = 0; i < urls.count; i++) {
      out += ObjC.unwrap(urls.objectAtIndex(i).path) + "\n";
    }
    return out;
  }
  var data = pb.dataForType($.NSPasteboardTypePNG);
  if (data.isNil()) {
    var tiff = pb.dataForType($.NSPasteboardTypeTIFF);
    if (!tiff.isNil()) {
      var rep = $.NSBitmapImageRep.imageRepWithData(tiff);
      if (!rep.isNil()) {
        data = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $.NSDictionary.dictionary);
      }
    }
  }
  if (data.isNil()) {
    return "empty\n";
  }
  if (!data.writeToFileAtomically($(argv[0]), true)) {
    throw new Error("cannot write image file");
  }
  return "image\n";
}
`

// Read returns copied files, or else PNG image data, from the macOS pasteboard.
func Read(ctx context.Context) (Content, error) {
	tmp, err := os.CreateTemp("", "gohome-clip-*.png")
	if err != nil {
		return Content{}, err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Close(); err != nil {
		return Content{}, err
	}

	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", darwinScript, tmpPath)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return Content{}, ctx.Err()
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return Content{}, fmt.Errorf("osascript: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return Content{}, err
	}
	files, image, err := parseDarwinOutput(string(out))
	if err != nil {
		return Content{}, err
	}
	if image {
		png, err := os.ReadFile(tmpPath)
		if err != nil {
			return Content{}, err
		}
		return Content{PNG: png}, nil
	}
	return Content{Files: files}, nil
}

// parseDarwinOutput reads the output of darwinScript.
func parseDarwinOutput(out string) (files []string, image bool, err error) {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	switch lines[0] {
	case "files":
		for _, l := range lines[1:] {
			if l != "" {
				files = append(files, l)
			}
		}
		if len(files) == 0 {
			return nil, false, errors.New("unexpected clipboard output: no files listed")
		}
		return files, false, nil
	case "image":
		return nil, true, nil
	case "empty":
		return nil, false, ErrEmpty
	}
	return nil, false, fmt.Errorf("unexpected clipboard output: %q", out)
}
