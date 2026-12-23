package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLogindKills(t *testing.T) {
	const session = "0::/user.slice/user-1000.slice/session-3.scope\n"
	const yes = "[Login]\nKillUserProcesses=yes\n"
	tests := []struct {
		name   string
		cgroup string
		confs  []string
		want   bool
	}{
		{"yes in a session", session, []string{yes}, true},
		{"no in a session", session, []string{"[Login]\nKillUserProcesses=no\n"}, false},
		{"not set", session, []string{"[Login]\n"}, false},
		{"no files", session, nil, false},
		{"drop-in yes after no", session, []string{"[Login]\nKillUserProcesses=no\n", yes}, true},
		{"drop-in no after yes", session, []string{yes, "[Login]\nKillUserProcesses=no\n"}, false},
		{"user service, not a session", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/x.scope\n", []string{yes}, false},
		{"commented out", session, []string{"[Login]\n#KillUserProcesses=yes\n"}, false},
		{"semicolon comment", session, []string{"[Login]\n;KillUserProcesses=yes\n"}, false},
		{"true", session, []string{"[Login]\nKillUserProcesses=true\n"}, true},
		{"on", session, []string{"[Login]\nKillUserProcesses=on\n"}, true},
		{"1", session, []string{"[Login]\nKillUserProcesses=1\n"}, true},
		{"upper case", session, []string{"[Login]\nKillUserProcesses=YES\n"}, true},
		{"spaces around equals", session, []string{"[Login]\n  KillUserProcesses = yes  \n"}, true},
		{"false", session, []string{"[Login]\nKillUserProcesses=false\n"}, false},
		{"off", session, []string{yes, "[Login]\nKillUserProcesses=off\n"}, false},
		{"0", session, []string{yes, "[Login]\nKillUserProcesses=0\n"}, false},
		{"empty value resets", session, []string{yes, "[Login]\nKillUserProcesses=\n"}, false},
		{"unknown value keeps the old one", session, []string{yes, "[Login]\nKillUserProcesses=maybe\n"}, true},
		{"other section", session, []string{"[Other]\nKillUserProcesses=yes\n"}, false},
		{"section changes back", session, []string{"[Other]\nX=1\n[Login]\nKillUserProcesses=yes\n[Other]\nKillUserProcesses=no\n"}, true},
		{"cgroup v1 line", "12:cpu:/\n1:name=systemd:/user.slice/user-1000.slice/session-3.scope\n", []string{yes}, true},
		{"scope name only as a part", "0::/user.slice/my-session-3.scope.d/x\n", []string{yes}, false},
		{"scope name with a prefix", "0::/user.slice/my-session-3.scope\n", []string{yes}, false},
		{"session id with letters", "0::/user.slice/user-1000.slice/session-c2.scope\n", []string{yes}, true},
		{"no id", "0::/user.slice/session-.scope\n", []string{yes}, false},
		{"empty cgroup", "", []string{yes}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logindKills(tt.cgroup, tt.confs); got != tt.want {
				t.Errorf("logindKills = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLogindConfPaths(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("usr/lib/systemd/logind.conf.d/10-a.conf")
	write("usr/lib/systemd/logind.conf.d/30-c.conf")
	write("usr/lib/systemd/logind.conf.d/50-same.conf")
	write("run/systemd/logind.conf.d/20-b.conf")
	write("run/systemd/logind.conf.d/50-same.conf")
	write("etc/systemd/logind.conf.d/50-same.conf")
	write("etc/systemd/logind.conf.d/05-first.conf")
	write("etc/systemd/logind.conf.d/readme.txt")
	got := logindConfPaths(root)
	d := func(rel string) string { return filepath.Join(root, rel) }
	want := []string{
		d("etc/systemd/logind.conf"),
		d("etc/systemd/logind.conf.d/05-first.conf"),
		d("usr/lib/systemd/logind.conf.d/10-a.conf"),
		d("run/systemd/logind.conf.d/20-b.conf"),
		d("usr/lib/systemd/logind.conf.d/30-c.conf"),
		d("etc/systemd/logind.conf.d/50-same.conf"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("logindConfPaths =\n%v\nwant\n%v", got, want)
	}
}

func TestLogindConfPathsMissingFolders(t *testing.T) {
	got := logindConfPaths(t.TempDir())
	if len(got) != 1 {
		t.Errorf("got %v, want only logind.conf", got)
	}
}
