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

func ReadObject(path string) (map[string]json.RawMessage, error) {
	_, obj, err := ReadRawObject(path)
	return obj, err
}

func ReadRaw(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func ReadRawObject(path string) ([]byte, map[string]json.RawMessage, error) {
	data, err := ReadRaw(path)
	if err != nil {
		return nil, nil, err
	}
	obj, err := parseObject(path, data)
	return data, obj, err
}

func parseObject(path string, data []byte) (map[string]json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(data)) == 0 {
		return obj, nil
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("%s is not a valid JSON object, not changed: %w", path, err)
	}
	if obj == nil {
		obj = map[string]json.RawMessage{}
	}
	return obj, nil
}

func WriteObject(path string, obj map[string]json.RawMessage) (written []byte, err error) {
	data, err := MarshalNoEscape(obj)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, err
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
		return nil, err
	}
	return data, nil
}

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

func CarryOver(base, old map[string]json.RawMessage, skip func(path []string) bool,
	ok func(map[string]json.RawMessage) error) (map[string]json.RawMessage, []string) {
	root := CloneObject(base)
	for before := -1; ; {
		var dropped []string
		carryInto(root, old, nil, root, skip, ok, &dropped)
		if len(dropped) == 0 || len(dropped) == before {
			return root, dropped
		}
		before = len(dropped)
	}
}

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

func CloneObject(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	maps.Copy(out, m)
	return out
}

func mustMarshal(m map[string]json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}
