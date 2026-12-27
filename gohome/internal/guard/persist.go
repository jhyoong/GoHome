package guard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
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
			return err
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
	unlock, err := lockPath(w.projectPath + ".lock")
	if err != nil {
		return fileError(w.projectPath, err)
	}
	defer unlock()

	var wf WhitelistFile
	if info, err := os.Stat(w.projectPath); err != nil || info.Size() > 0 {
		if wf, _, err = loadJSONFile[WhitelistFile](w.projectPath); err != nil {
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

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(wf); err != nil {
		return err
	}
	if err := tools.WriteFileAtomic(w.projectPath, buf.Bytes(), 0o600); err != nil {
		return fileError(w.projectPath, err)
	}
	return nil
}

func lockPath(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

func NormalizeRule(tool, pattern string) (rule, warn string, err error) {
	switch tool {
	case "shell":
		if rule, err = NormalizePattern(pattern); err != nil {
			return "", "", err
		}
		if _, warn, err = ValidatePattern(rule); err != nil {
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
