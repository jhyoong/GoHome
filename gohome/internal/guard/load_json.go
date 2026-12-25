package guard

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
)

func loadJSONFile[T any](path, kind, treatedAs string) (T, bool) {
	var v T
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("guard: cannot read "+kind+" file", "path", path, "err", err)
		}
		return v, false
	}
	if err := json.Unmarshal(data, &v); err != nil {
		slog.Warn("guard: malformed "+kind+" JSON, treating as "+treatedAs, "path", path, "err", err)
		var zero T
		return zero, false
	}
	return v, true
}
