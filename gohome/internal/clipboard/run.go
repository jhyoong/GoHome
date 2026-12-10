//go:build !windows

package clipboard

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// run runs one clipboard command and returns its output and trimmed stderr.
func run(ctx context.Context, path string, args []string) ([]byte, string, error) {
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = &buf
	out, err := cmd.Output()
	stderr := strings.TrimSpace(buf.String())
	if err != nil {
		if ctx.Err() != nil {
			return nil, stderr, ctx.Err()
		}
		if stderr != "" {
			return nil, stderr, fmt.Errorf("%s: %s", cmd.Args[0], stderr)
		}
		return nil, stderr, fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return out, stderr, nil
}
