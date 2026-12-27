package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type source struct {
	name string
	obj  map[string]json.RawMessage
}

type sources [2]source

func (src *sources) filesOf(path []string) []string {
	for n := len(path); n > 0; n-- {
		var files []string
		for _, f := range src {
			if _, ok := Lookup(f.obj, path[:n]); ok {
				files = append(files, f.name)
			}
		}
		if len(files) == 0 {
			continue
		}
		if n == len(path) {
			return files[len(files)-1:]
		}
		return files
	}
	return nil
}

type keyError struct {
	path []string
	err  error
}

func (e *keyError) Error() string { return e.err.Error() }
func (e *keyError) Unwrap() error { return e.err }

func atKey(err error, path ...string) error {
	if err == nil {
		return nil
	}
	return &keyError{path: path, err: err}
}

func (s Settings) nameFile(err error) error {
	if err == nil || s.sources == nil {
		return err
	}
	var paths [][]string
	var ke *keyError
	for rest := err; errors.As(rest, &ke); rest = ke.err {
		paths = append(paths, ke.path)
	}
	var files []string
	for _, src := range s.sources {
		for _, p := range paths {
			if slices.Contains(s.sources.filesOf(p), src.name) && !slices.Contains(files, src.name) {
				files = append(files, src.name)
			}
		}
	}
	if len(files) == 0 {
		return err
	}
	return fmt.Errorf("%s: %w", strings.Join(files, " and "), err)
}
