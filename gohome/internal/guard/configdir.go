package guard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// SetConfigDirs sets the gohome config directories (global and project).
// Writes inside them always prompt the user. Each dir is stored absolute and
// symlink-resolved; a dir that does not exist keeps its plain absolute path.
func (g *Guard) SetConfigDirs(dirs ...string) {
	g.configDirs = g.configDirs[:0:0]
	for _, d := range dirs {
		if d == "" {
			continue
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			abs = r
		}
		g.configDirs = append(g.configDirs, abs)
	}
}

// isConfigWrite reports whether a write or edit call targets a path inside
// one of dirs. dirs must already be absolute and symlink-resolved.
func isConfigWrite(dirs []string, tool string, input json.RawMessage) bool {
	if len(dirs) == 0 || (tool != "write" && tool != "edit") {
		return false
	}
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(input, &args); err != nil || args.Path == "" {
		return false
	}
	p, err := filepath.Abs(args.Path)
	if err != nil {
		return false
	}
	p = resolveExistingParent(p)
	for _, d := range dirs {
		if within(d, p) {
			return true
		}
	}
	return false
}

// resolveExistingParent resolves symlinks of the nearest existing ancestor of
// p and re-attaches the part that does not exist yet.
func resolveExistingParent(p string) string {
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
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
