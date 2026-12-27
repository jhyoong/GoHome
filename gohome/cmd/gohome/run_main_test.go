package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const mainArgsEnv = "GOHOME_TEST_MAIN_ARGS"

func TestMain(m *testing.M) {
	list, ok := os.LookupEnv(mainArgsEnv)
	if !ok {
		_ = flag.Set("test.parallel", "20")
		os.Exit(runTests(m))
	}
	var args []string
	if err := json.Unmarshal([]byte(list), &args); err != nil {
		panic(err)
	}
	os.Args = append([]string{"gohome"}, args...)
	dropTestFlags()
	main()
}

func runTests(m *testing.M) int {
	if testing.CoverMode() != "" && os.Getenv("GOCOVERDIR") == "" {
		dir, err := os.MkdirTemp("", "gohome-cover-*")
		if err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		_ = os.Setenv("GOCOVERDIR", dir)
	}
	return m.Run()
}

func dropTestFlags() {
	flags := flag.NewFlagSet("gohome", flag.ExitOnError)
	flag.VisitAll(func(f *flag.Flag) {
		if !strings.HasPrefix(f.Name, "test.") {
			flags.Var(f.Value, f.Name, f.Usage)
		}
	})
	flag.CommandLine = flags
}

func mainCommand(userHome, cwd string, args ...string) *exec.Cmd {
	list, _ := json.Marshal(args)
	cmd := exec.Command(os.Args[0])
	cmd.Dir = cwd
	cmd.Env = []string{mainArgsEnv + "=" + string(list), "HOME=" + userHome, "USERPROFILE=" + userHome, "GOCOVERDIR=" + os.Getenv("GOCOVERDIR")}
	return cmd
}

func runToEnd(t *testing.T, cmd *exec.Cmd) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	timer := time.AfterFunc(30*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}
