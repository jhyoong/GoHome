package guard

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// SetConfigDirs sets the directories that writes may not touch without a
// prompt: the gohome config directories and the skill folders. Each dir is
// stored absolute and resolved the same way as a write target (resolvePath),
// so a dir that does not exist yet still matches when its parent path holds a
// symlink.
func (g *Guard) SetConfigDirs(dirs ...string) {
	g.configDirs = nil
	for _, d := range dirs {
		if d == "" {
			continue
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		g.configDirs = append(g.configDirs, resolvePath(abs))
	}
}

// isConfigWrite reports whether a write or edit call targets a path inside
// one of dirs. dirs must already be absolute and symlink-resolved. A relative
// path resolves against the session's shell folder, as the file tools do.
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
			return false
		}
		p = cwd + string(os.PathSeparator) + p
	}
	p = resolvePath(p)
	for _, d := range dirs {
		if within(d, p) {
			return true
		}
	}
	return false
}

const maxSymlinks = 40

func splitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == os.PathSeparator })
}

// resolvePath resolves p the way the OS would: one component at a time from
// the left, following symlinks (including dangling ones) before applying "..".
// Components after the first one that does not exist are kept literally.
// If too many links are followed, p is returned unchanged.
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

// canonicalPrefix joins vol and parts into a path, then rewrites its longest
// existing prefix with filepath.EvalSymlinks. Symlinks are already followed by
// resolvePath; this step makes the path match SetConfigDirs, which also uses
// EvalSymlinks. On Windows it expands 8.3 short names (C:\Users\RUNNER~1).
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
