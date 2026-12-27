package guard

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func resolveConfigDirs(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = resolvePath(abs)
		}
		out = append(out, d)
	}
	return out
}

func isConfigWrite(ctx context.Context, dirs []string, tool string, input json.RawMessage) bool {
	if len(dirs) == 0 || (tool != "write" && tool != "edit") {
		return false
	}
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(input, &args); err != nil || args.Path == "" {
		return false
	}
	p := tools.ResolvePath(ctx, args.Path)
	if !filepath.IsAbs(p) {
		cwd, err := os.Getwd()
		if err != nil {
			return true
		}
		p = cwd + string(os.PathSeparator) + p
	}
	p = resolvePath(p)
	for _, d := range dirs {
		if !filepath.IsAbs(d) || within(d, p) {
			return true
		}
	}
	return sameAsDir(dirs, p)
}

func sameAsDir(dirs []string, p string) bool {
	var infos []os.FileInfo
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil {
			infos = append(infos, fi)
		}
	}
	if len(infos) == 0 {
		return false
	}
	for a := p; ; {
		if fi, err := os.Stat(a); err == nil {
			for _, d := range infos {
				if os.SameFile(fi, d) {
					return true
				}
			}
		}
		up := filepath.Dir(a)
		if up == a {
			return false
		}
		a = up
	}
}

const maxSymlinks = 40

func splitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == os.PathSeparator })
}

func resolvePath(p string) string {
	sep := string(os.PathSeparator)
	vol := filepath.VolumeName(p)
	parts := splitPath(p[len(vol):])
	var cur []string
	exists := true
	links := 0
	for len(parts) > 0 {
		c := parts[0]
		parts = parts[1:]
		switch c {
		case ".":
			continue
		case "..":
			if len(cur) > 0 {
				cur = cur[:len(cur)-1]
			}
			exists = true
			continue
		}
		if exists {
			next := vol + sep + strings.Join(append(append([]string{}, cur...), c), sep)
			fi, err := os.Lstat(next)
			switch {
			case err != nil:
				exists = false
			case fi.Mode()&os.ModeSymlink != 0:
				links++
				if links > maxSymlinks {
					return p
				}
				t, err := os.Readlink(next)
				if err != nil {
					exists = false
					break
				}
				if filepath.IsAbs(t) {
					vol = filepath.VolumeName(t)
					t = t[len(vol):]
					cur = nil
				}
				parts = append(splitPath(t), parts...)
				continue
			}
		}
		cur = append(cur, c)
	}
	return canonicalPrefix(vol, cur)
}

func canonicalPrefix(vol string, parts []string) string {
	sep := string(os.PathSeparator)
	for i := len(parts); i >= 0; i-- {
		prefix := vol + sep + strings.Join(parts[:i], sep)
		if _, err := os.Lstat(prefix); err != nil {
			continue
		}
		r, err := filepath.EvalSymlinks(prefix)
		if err != nil {
			break
		}
		return filepath.Join(append([]string{r}, parts[i:]...)...)
	}
	return vol + sep + strings.Join(parts, sep)
}

func within(dir, p string) bool {
	if hostGOOS == "darwin" || hostGOOS == "windows" {
		dir, p = strings.ToLower(dir), strings.ToLower(p)
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
