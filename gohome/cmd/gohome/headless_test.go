package main

import (
	"os"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/headless"
)

func TestResolveApprove(t *testing.T) {
	cases := []struct {
		name       string
		approve    string
		approveSet bool
		yolo, auto bool
		prompt     string
		want       headless.Policy
		wantErr    string
	}{
		{"default deny", "", false, false, false, "x", headless.PolicyDeny, ""},
		{"yolo shorthand", "", false, true, false, "x", headless.PolicyYolo, ""},
		{"approve auto", "auto", true, false, false, "x", headless.PolicyAuto, ""},
		{"approve deny with yolo", "deny", true, true, false, "x", "", "--yolo"},
		{"approve yolo with yolo", "yolo", true, true, false, "x", headless.PolicyYolo, ""},
		{"approve without prompt", "deny", true, false, false, "", "", "--prompt"},
		{"ask one-shot", "ask", true, false, false, "x", "", "--prompt -"},
		{"ask jsonl", "ask", true, false, false, "-", headless.PolicyAsk, ""},
		{"auto with prompt", "", false, false, true, "x", "", "--approve=auto"},
		{"unknown policy", "maybe", true, false, false, "x", "", "maybe"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveApprove(c.approve, c.approveSet, c.yolo, c.auto, c.prompt)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("got (%q, %v), want error containing %q", got, err, c.wantErr)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got (%q, %v), want %q", got, err, c.want)
			}
		})
	}
}

func TestTakeSudoPasswordEnv(t *testing.T) {
	t.Setenv("GOHOME_SUDO_PASSWORD", "pw")
	if got := takeSudoPasswordEnv(); got != "pw" {
		t.Fatalf("got %q, want pw", got)
	}
	if _, ok := os.LookupEnv("GOHOME_SUDO_PASSWORD"); ok {
		t.Fatal("GOHOME_SUDO_PASSWORD still set")
	}
}

func TestHeadlessExitCode(t *testing.T) {
	cases := []struct {
		interrupted, hadErr bool
		refused             int
		want                int
	}{
		{false, false, 0, 0},
		{false, false, 2, 3},
		{false, true, 2, 1},
		{true, true, 2, 130},
		{true, false, 0, 130},
	}
	for _, c := range cases {
		if got := headlessExitCode(c.interrupted, c.hadErr, c.refused); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}
