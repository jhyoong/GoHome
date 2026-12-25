package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func (w *Whitelist) AddProject(tool, pattern string) error {
	pattern, _, err := NormalizeRule(tool, pattern)
	if err != nil {
		return err
	}
	return w.save(tool, pattern)
}

func (w *Whitelist) AddEveryURL() error { return w.save("web_fetch", "") }

func (w *Whitelist) save(tool, pattern string) error {
	isHost := tool == "web_fetch" && pattern != ""

	w.mu.Lock()
	defer w.mu.Unlock()

	var re *regexp.Regexp
	var err error
	if tool == "shell" {
		re, err = compileShellPattern(pattern)
		if err != nil {
			return err
		}
	}

	if w.projectPath != "" {
		if err := w.persistToFile(tool, pattern); err != nil {
			return fileError(w.projectPath, err)
		}
	}

	if tool == "shell" {
		alreadyPresent := slices.ContainsFunc(w.shell, func(have *regexp.Regexp) bool {
			return have.String() == re.String()
		})
		if !alreadyPresent {
			w.shell = append(w.shell, re)
		}
	} else if isHost {
		if !slices.Contains(w.hosts, pattern) {
			w.hosts = append(w.hosts, pattern)
		}
	} else {
		w.tools[tool] = struct{}{}
	}
	return nil
}

func (w *Whitelist) persistToFile(tool, pattern string) error {
	if err := os.MkdirAll(filepath.Dir(w.projectPath), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(w.projectPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if err := lockFile(f); err != nil {
		return err
	}
	defer unlockFile(f) //nolint:errcheck

	var wf WhitelistFile
	info, _ := f.Stat()
	if info != nil && info.Size() > 0 {
		dec := json.NewDecoder(f)
		if err := dec.Decode(&wf); err != nil {
			return err
		}
	}

	if tool == "shell" {
		if !containsPattern(wf.Shell, pattern) {
			wf.Shell = append(wf.Shell, pattern)
		}
	} else if tool == "web_fetch" && pattern != "" {
		if !slices.Contains(wf.WebFetchHosts, pattern) {
			wf.WebFetchHosts = append(wf.WebFetchHosts, pattern)
		}
	} else {
		if !slices.Contains(wf.Tools, tool) {
			wf.Tools = append(wf.Tools, tool)
		}
	}

	if wf.Tools == nil {
		wf.Tools = []string{}
	}
	if wf.Shell == nil {
		wf.Shell = []string{}
	}

	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(wf)
}

func NormalizeRule(tool, pattern string) (rule, warn string, err error) {
	switch tool {
	case "shell":
		if rule, err = NormalizePattern(pattern); err != nil {
			return "", "", err
		}
		if warn, err = ValidatePattern(rule); err != nil {
			return "", "", err
		}
		return rule, warn, nil
	case "web_fetch":
		if rule, err = NormalizeHost(pattern); err != nil {
			return "", "", err
		}
		return rule, "", nil
	}
	return pattern, "", nil
}

func NormalizePattern(pattern string) (string, error) {
	anchored := pattern
	if !strings.HasPrefix(anchored, "^") {
		anchored = "^" + anchored
	}
	if strings.TrimSpace(strings.TrimPrefix(anchored, "^")) == "" {
		return "", errors.New("pattern is empty")
	}
	if _, err := regexp.Compile(anchored); err != nil {
		return "", fmt.Errorf("invalid pattern: %s", regexProblem(err))
	}
	return anchored, nil
}

func compileShellPattern(pattern string) (*regexp.Regexp, error) {
	norm, err := NormalizePattern(pattern)
	if err != nil {
		return nil, err
	}
	return regexp.Compile("^(?:" + strings.TrimPrefix(norm, "^") + ")")
}

func containsPattern(slice []string, pattern string) bool {
	return slices.ContainsFunc(slice, func(v string) bool {
		n, err := NormalizePattern(v)
		return err == nil && n == pattern
	})
}
