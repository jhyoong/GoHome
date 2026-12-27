//go:build !windows

package clipboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var errNoCopyTool = errors.New("no copy program found, install wl-clipboard, xclip or xsel")

func copyCommands() [][]string {
	if runtime.GOOS == "darwin" {
		return [][]string{{"pbcopy"}}
	}
	cmds := [][]string{
		{"xclip", "-in", "-selection", "clipboard"},
		{"xsel", "--input", "--clipboard"},
		{"termux-clipboard-set"},
		{"clip.exe"},
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		cmds = append([][]string{{"wl-copy"}}, cmds...)
	}
	return cmds
}

func Write(ctx context.Context, text string) error {
	for _, c := range copyCommands() {
		path, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, path, c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		cmd.WaitDelay = time.Second
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s: %w", c[0], err)
		}
		return nil
	}
	return errNoCopyTool
}
