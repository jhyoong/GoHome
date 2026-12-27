package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

var shellWaitDelay = 2 * time.Second

type ShellTool struct {
	DefaultTimeoutMs      int
	MaxTimeoutMs          int
	AllowCdOutsideProject bool
}

func (s ShellTool) Name() string { return "shell" }

func (s ShellTool) timeouts() (defaultMs, maxMs int) {
	defaultMs = s.DefaultTimeoutMs
	if defaultMs <= 0 {
		defaultMs = config.DefaultShellTimeoutMs
	}
	maxMs = s.MaxTimeoutMs
	if maxMs <= 0 {
		maxMs = config.DefaultMaxShellTimeoutMs
	}
	return defaultMs, maxMs
}

func (s ShellTool) Description() string {
	defaultMs, maxMs := s.timeouts()
	kind := "shell"
	if runtime.GOOS == "windows" {
		kind = "PowerShell"
	}
	return fmt.Sprintf("Execute a %s command. "+
		"Each call runs in a new shell. The first call starts in the working directory. "+
		"%s"+
		"Environment variables do not carry over. "+
		"Default timeout is %d ms; max is %d ms. "+
		"stdout and stderr are merged. "+
		"The result starts with a line [exit code N] added by the tool; the command output follows it. "+
		"Long output keeps the first and last %d KiB. "+
		"Non-zero exit codes are reported as normal results, not errors. "+
		"Timeout or kill failures return IsError.",
		kind, s.dirRule(), defaultMs, maxMs, shellOutputKeep/1024)
}

func (s ShellTool) dirRule() string {
	if s.AllowCdOutsideProject {
		return "The folder the shell ends in carries over to the next call. "
	}
	return "The folder the shell ends in carries over to the next call if it is inside the working directory; " +
		"otherwise the next call starts in the working directory again. "
}

func (s ShellTool) InputSchema() json.RawMessage {
	defaultMs, maxMs := s.timeouts()
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{"type": "string", "description": "Shell command to run"},
			"timeout_ms": map[string]any{"type": "integer", "description": fmt.Sprintf(
				"Timeout in milliseconds (default %d, max %d)", defaultMs, maxMs)},
		},
		"required": []string{"command"},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		panic("shell: marshal schema: " + err.Error())
	}
	return raw
}

type shellInput struct {
	Command   string          `json:"command"`
	TimeoutMs *int            `json:"timeout_ms"`
	CWD       json.RawMessage `json:"cwd"`
}

const SudoPreauthFailedMarker = "gohome: sudo pre-authentication failed, command not run"

func wrapSudoPreauth(command string) string {
	return "sudo -S -v -p '' <&3 || { echo '" + SudoPreauthFailedMarker + "' >&2; exit 1; }\n" +
		"exec 3<&-\n" +
		command + "\n\n" +
		"exit $?\n"
}

func sudoPasswordPipe(password string) (*os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	_, err = w.WriteString(password + "\n")
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	return r, nil
}

func (s ShellTool) Execute(ctx context.Context, in json.RawMessage) (res Result, err error) {
	var inp shellInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return failf("shell: invalid input: %v", err)
	}
	if inp.CWD != nil {
		return failf("shell: the cwd field is not supported; run cd <dir> instead, and later calls start in that folder")
	}

	defaultTimeout, maxTimeout := s.timeouts()

	timeoutMs := defaultTimeout
	if inp.TimeoutMs != nil && *inp.TimeoutMs > 0 {
		timeoutMs = min(*inp.TimeoutMs, maxTimeout)
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	sess := SessionFrom(ctx)
	var dir, notice, pwdFile string
	if sess != nil {
		dir, notice = startDir(sess)
		f, err := os.CreateTemp("", "gohome-pwd-*")
		if err != nil {
			return failf("shell: folder tracking file: %v", err)
		}
		pwdFile = f.Name()
		_ = f.Close()
		defer func() { _ = os.Remove(pwdFile) }()
		defer func() { res.Content = appendNotice(res.Content, notice) }()
	}

	script := inp.Command
	var passwordFile *os.File
	if pw := SudoPasswordFrom(ctx); pw != "" && runtime.GOOS != "windows" {
		f, err := sudoPasswordPipe(pw)
		if err != nil {
			return failf("shell: sudo password pipe: %v", err)
		}
		defer func() { _ = f.Close() }()
		passwordFile = f
		script = wrapSudoPreauth(inp.Command)
	}

	if pwdFile != "" {
		script = trackDir(script)
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", script)
	}
	tree := isolateProcessTree(cmd)
	defer tree.close()
	var killed atomic.Bool
	cancelProcess := cmd.Cancel
	cmd.Cancel = func() error {
		err := cancelProcess()
		if err == nil {
			killed.Store(true)
		}
		return err
	}
	cmd.WaitDelay = shellWaitDelay
	cmd.Dir = dir
	if pwdFile != "" {
		cmd.Env = append(os.Environ(), pwdFileEnv+"="+pwdFile)
	}

	if passwordFile != nil {
		cmd.ExtraFiles = []*os.File{passwordFile}
	}

	output := newCappedBuffer(shellOutputKeep, shellOutputKeep)
	cmd.Stdout, cmd.Stderr = output, output

	startErr := cmd.Start()
	var waitErr error
	if startErr == nil {
		tree.add(cmd.Process)
		waitErr = cmd.Wait()
	}

	stopped := killed.Load() || (startErr != nil && ctx.Err() != nil)
	if stopped && ctx.Err() == context.DeadlineExceeded {
		return Result{IsError: true, Content: withPartialOutput(fmt.Sprintf("shell: timed out after %dms", timeoutMs), output.String())}, nil
	}
	if stopped && ctx.Err() == context.Canceled {
		return Result{IsError: true, Content: withPartialOutput("shell: cancelled", output.String())}, nil
	}

	if startErr != nil {
		return failf("shell: failed to start: %v", startErr)
	}

	outputStillOpen := errors.Is(waitErr, exec.ErrWaitDelay)
	if _, exited := waitErr.(*exec.ExitError); waitErr != nil && !exited && !outputStillOpen {
		return failf("shell: command error: %v", waitErr)
	}

	if sess != nil {
		if n := s.updateDir(sess, pwdFile); n != "" {
			notice = strings.TrimPrefix(notice+"\n"+n, "\n")
		}
	}

	captured := strings.TrimRight(output.String(), "\n")
	content := fmt.Sprintf("[exit code %d]\n%s", cmd.ProcessState.ExitCode(), captured)
	if captured != "" {
		content += "\n"
	}
	if outputStillOpen {
		content += "[shell: a background process still holds the output open; remaining output ignored]\n"
	}

	return Result{Content: content}, nil
}

func withPartialOutput(msg, out string) string {
	out = strings.TrimRight(out, "\n")
	if out == "" {
		return msg
	}
	return msg + "\n" + out
}
