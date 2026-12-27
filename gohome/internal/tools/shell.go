package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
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
		return Result{IsError: true, Content: "shell: invalid input: " + err.Error()}, nil
	}
	if inp.CWD != nil {
		return Result{IsError: true, Content: "shell: the cwd field is not supported; run cd <dir> instead, and later calls start in that folder"}, nil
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
			return Result{IsError: true, Content: "shell: folder tracking file: " + err.Error()}, nil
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
			return Result{IsError: true, Content: "shell: sudo password pipe: " + err.Error()}, nil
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

	pr, pw := io.Pipe()

	cmd.Stdout = pw
	cmd.Stderr = pw

	captureBuf := newCappedBuffer(shellOutputKeep, shellOutputKeep)
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(captureBuf, pr)
	}()

	startErr := cmd.Start()
	var waitErr error
	if startErr == nil {
		tree.add(cmd.Process)
		waitErr = cmd.Wait()
	}
	pw.CloseWithError(io.EOF)
	wg.Wait()

	stopped := killed.Load() || (startErr != nil && ctx.Err() != nil)
	if stopped && ctx.Err() == context.DeadlineExceeded {
		return Result{IsError: true, Content: withPartialOutput(fmt.Sprintf("shell: timed out after %dms", timeoutMs), captureBuf.String())}, nil
	}
	if stopped && ctx.Err() == context.Canceled {
		return Result{IsError: true, Content: withPartialOutput("shell: cancelled", captureBuf.String())}, nil
	}

	if startErr != nil {
		return Result{IsError: true, Content: fmt.Sprintf("shell: failed to start: %v", startErr)}, nil
	}

	exitCode := 0
	bgNote := false
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		bgNote = true
		if cmd.ProcessState != nil {
			exitCode = cmd.ProcessState.ExitCode()
		}
	} else if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return Result{IsError: true, Content: fmt.Sprintf("shell: command error: %v", waitErr)}, nil
		}
	}

	if sess != nil {
		if n := s.updateDir(sess, pwdFile); n != "" {
			notice = strings.TrimPrefix(notice+"\n"+n, "\n")
		}
	}

	captured := strings.TrimRight(captureBuf.String(), "\n")
	content := fmt.Sprintf("[exit code %d]\n%s", exitCode, captured)
	if captured != "" {
		content += "\n"
	}
	if bgNote {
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
