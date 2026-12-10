package guard

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
)

// loadJSONFile reads and decodes a JSON file of kind (such as "denylist") at
// path. It returns (value, true) on success and (zero, false) when the file
// is missing, unreadable or malformed. Only a missing file is silent. The
// malformed-JSON log line says the file is treated as treatedAs.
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
