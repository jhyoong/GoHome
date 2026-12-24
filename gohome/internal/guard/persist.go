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

// AddProject persists a new tool or shell pattern into the project whitelist file
// and then updates the in-memory Whitelist. If saving fails, memory is left
// unchanged.
//
// For tool == "shell": pattern is appended to the shell list (no-op if already present).
// For tool == "web_fetch" with a pattern: the host is appended to webFetchHosts.
// For any other tool, or web_fetch with no pattern: tool is appended to the
// tools list (no-op if already present).
//
// The in-process sync.Mutex (w.mu) guards the whole read-modify-write together with
// an OS-level file lock so concurrent processes also stay consistent.
//
// A missing project file (or its parent directories) is created on demand.
// A missing projectPath is a no-op for the file portion; in-memory state is
// still updated.
func (w *Whitelist) AddProject(tool, pattern string) error {
	// Validate and normalize before touching memory or the file.
	pattern, _, err := NormalizeRule(tool, pattern)
	if err != nil {
		return err
	}
	isHost := tool == "web_fetch" && pattern != ""

	w.mu.Lock()
	defer w.mu.Unlock()

	var re *regexp.Regexp
	if tool == "shell" {
		re, err = compileShellPattern(pattern)
		if err != nil {
			return err
		}
	}

	// Save the file first: a rule that could not be saved must not stay
	// active in memory.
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

// persistToFile reads the project whitelist file, merges the new entry, and writes it back.
// Must be called with w.mu already held.
func (w *Whitelist) persistToFile(tool, pattern string) error {
	if err := os.MkdirAll(filepath.Dir(w.projectPath), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(w.projectPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	// Acquire OS-level exclusive file lock.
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

	// A nil list would be written as null.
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

// NormalizeRule checks a rule about to be saved for tool and returns it in
// its stored form, with a warning for a shell pattern that is allowed but
// broad. A shell pattern is normalized (NormalizePattern) and checked
// (ValidatePattern); a web_fetch host is normalized (NormalizeHost). Other
// rules are returned as given.
func NormalizeRule(tool, pattern string) (rule, warn string, err error) {
	switch {
	case tool == "shell":
		if rule, err = NormalizePattern(pattern); err != nil {
			return "", "", err
		}
		if warn, err = ValidatePattern(rule); err != nil {
			return "", "", err
		}
		return rule, warn, nil
	case tool == "web_fetch" && pattern != "":
		if rule, err = NormalizeHost(pattern); err != nil {
			return "", "", err
		}
		return rule, "", nil
	}
	return pattern, "", nil
}

// NormalizePattern returns pattern in its one stored form (anchored with "^").
// It rejects a pattern that is empty or whitespace-only (with or without the
// "^"), since that would match every command, and a pattern that is not a
// valid regex.
func NormalizePattern(pattern string) (string, error) {
	anchored := pattern
	if !strings.HasPrefix(anchored, "^") {
		anchored = "^" + anchored
	}
	if strings.TrimSpace(strings.TrimPrefix(anchored, "^")) == "" {
		return "", errors.New("pattern is empty")
	}
	if _, err := regexp.Compile(anchored); err != nil {
		return "", fmt.Errorf("invalid pattern: %w", err)
	}
	return anchored, nil
}

// compileShellPattern compiles pattern for matching. The normalized pattern is
// wrapped as ^(?:...) so the anchor covers the whole pattern, including
// top-level alternation ("ls|rm" must not match "rm" anywhere in a command).
func compileShellPattern(pattern string) (*regexp.Regexp, error) {
	norm, err := NormalizePattern(pattern)
	if err != nil {
		return nil, err
	}
	return regexp.Compile("^(?:" + strings.TrimPrefix(norm, "^") + ")")
}

// containsPattern reports whether slice already holds pattern, comparing the
// normalized forms so "ls" and "^ls" count as the same rule.
func containsPattern(slice []string, pattern string) bool {
	return slices.ContainsFunc(slice, func(v string) bool {
		n, err := NormalizePattern(v)
		return err == nil && n == pattern
	})
}
