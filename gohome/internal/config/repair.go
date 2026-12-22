package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ReadObject reads the JSON object in the file at path. A missing or empty
// file gives an empty object. A file that is not a JSON object is an error,
// so the caller does not overwrite it.
func ReadObject(path string) (map[string]json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return obj, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return obj, nil
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("%s is not a valid JSON object, not changed: %w", path, err)
	}
	if obj == nil { // the file held "null"
		obj = map[string]json.RawMessage{}
	}
	return obj, nil
}

// WriteObject writes obj to path as indented JSON, through a temp file in
// the same folder and a rename, so a crash never leaves a partly written
// file. New files and folders are owner-only, since the file may hold a
// literal API key. An existing file keeps its mode, and a symlink stays a
// link to the replaced file.
func WriteObject(path string, obj map[string]json.RawMessage) error {
	data, err := MarshalNoEscape(obj)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// MarshalNoEscape encodes v as indented JSON without HTML escaping, so "&"
// stays readable in the file.
func MarshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LoadGlobalObject is Load with the global layer taken from global instead
// of a file. It is used to check a settings object before it is written.
func LoadGlobalObject(global map[string]json.RawMessage, projectPath string) (Settings, error) {
	data, err := json.Marshal(global)
	if err != nil {
		return Settings{}, err
	}
	l, err := parseLayer(data, "the new settings")
	if err != nil {
		return Settings{}, err
	}
	project, err := readLayer(projectPath)
	if err != nil {
		return Settings{}, err
	}
	return merge(l, "the new settings", project, projectPath, true)
}

// Backup copies the file at path to path.bak-YYYYMMDD-HHMMSS (owner-only)
// and returns the backup path. The original is not changed.
func Backup(path string, now time.Time) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	dst := path + ".bak-" + now.Format("20060102-150405")
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return "", err
	}
	return dst, nil
}

// CarryOver adds the keys of old to base, one at a time in sorted order.
// A key whose path skip reports true is left out, also inside an object
// that base lacks. A key that base lacks is added and kept only if ok
// accepts the result. When both hold an object
// under a key, CarryOver recurses into it and base's values win. It returns
// the result and the dotted paths of the keys that ok rejected.
func CarryOver(base, old map[string]json.RawMessage, skip func(path []string) bool,
	ok func(map[string]json.RawMessage) error) (map[string]json.RawMessage, []string) {
	root := CloneObject(base)
	var dropped []string
	carryInto(root, old, nil, root, skip, ok, &dropped)
	return root, dropped
}

// carryInto carries old into cur, the object at path inside root.
func carryInto(cur, old map[string]json.RawMessage, path []string, root map[string]json.RawMessage,
	skip func([]string) bool, ok func(map[string]json.RawMessage) error, dropped *[]string) {
	for _, k := range slices.Sorted(maps.Keys(old)) {
		p := append(append([]string(nil), path...), k)
		if skip(p) {
			continue
		}
		if have, exists := cur[k]; exists {
			var hm, om map[string]json.RawMessage
			if isObject(have) && isObject(old[k]) &&
				json.Unmarshal(have, &hm) == nil && json.Unmarshal(old[k], &om) == nil {
				carryInto(hm, om, p, root, skip, ok, dropped)
				cur[k] = mustMarshal(hm)
				setPath(root, path, cur)
			}
			continue
		}
		v, keep := prune(old[k], p, skip)
		if !keep {
			continue
		}
		cur[k] = v
		setPath(root, path, cur)
		if ok(root) != nil {
			delete(cur, k)
			setPath(root, path, cur)
			*dropped = append(*dropped, strings.Join(p, "."))
		}
	}
}

// prune removes the sub-keys of v whose paths skip reports, at any depth.
// keep is false when pruning left an object with nothing in it.
func prune(v json.RawMessage, path []string, skip func([]string) bool) (json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if !isObject(v) || json.Unmarshal(v, &m) != nil {
		return v, true
	}
	removed := false
	for k, sub := range m {
		p := append(append([]string(nil), path...), k)
		pv, keep := prune(sub, p, skip)
		if skip(p) || !keep {
			delete(m, k)
			removed = true
			continue
		}
		m[k] = pv
	}
	if removed && len(m) == 0 {
		return nil, false
	}
	return mustMarshal(m), true
}

// setPath stores obj at path inside root, re-encoding each parent.
func setPath(root map[string]json.RawMessage, path []string, obj map[string]json.RawMessage) {
	if len(path) == 0 {
		return
	}
	parents := []map[string]json.RawMessage{root}
	for _, k := range path[:len(path)-1] {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(parents[len(parents)-1][k], &m)
		parents = append(parents, m)
	}
	child := mustMarshal(obj)
	for i := len(path) - 1; i >= 0; i-- {
		parents[i][path[i]] = child
		child = mustMarshal(parents[i])
	}
}

// CloneObject returns a copy of m. The raw values are shared, which is safe
// because they are never changed in place.
func CloneObject(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	maps.Copy(out, m)
	return out
}

// mustMarshal encodes an object of raw values without HTML escaping, which
// cannot fail.
func mustMarshal(m map[string]json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}
