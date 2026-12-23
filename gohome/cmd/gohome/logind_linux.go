//go:build linux

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const logindNoticeText = "Logging out will end gohome, even in the background (logind KillUserProcesses=yes). " +
	"To keep it running: loginctl enable-linger, then start gohome with systemd-run --user --scope gohome."

// sessionScope matches a login session scope as one path element.
var sessionScope = regexp.MustCompile(`(?m)(^|/)session-[A-Za-z0-9]+\.scope(/|$)`)

// logindNotice returns the startup notice when logout will kill this process, else "".
// Files that are missing or unreadable are skipped.
func logindNotice() string {
	cgroup, err := os.ReadFile("/proc/self/cgroup")
	if err != nil || !sessionScope.Match(cgroup) {
		return ""
	}
	var confs []string
	for _, p := range logindConfPaths("/") {
		if b, err := os.ReadFile(p); err == nil {
			confs = append(confs, string(b))
		}
	}
	if logindKills(string(cgroup), confs) {
		return logindNoticeText
	}
	return ""
}

// logindConfPaths returns logind.conf, then the drop-ins in order of file
// name. A name in several folders is used once: /etc wins over /run, and /run
// over /usr/lib. The paths are under root.
func logindConfPaths(root string) []string {
	main := filepath.Join(root, "etc/systemd/logind.conf")
	// Lowest priority first, so a later folder overwrites an earlier one.
	dirs := []string{"usr/lib/systemd/logind.conf.d", "run/systemd/logind.conf.d", "etc/systemd/logind.conf.d"}
	byName := map[string]string{}
	for _, d := range dirs {
		dir := filepath.Join(root, d)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				byName[e.Name()] = filepath.Join(dir, e.Name())
			}
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	paths := []string{main}
	for _, n := range names {
		paths = append(paths, byName[n])
	}
	return paths
}

// logindKills reports whether cgroup (the text of /proc/self/cgroup) is in a
// login session scope and confs (logind.conf, then logind.conf.d/*.conf in
// name order) set KillUserProcesses=yes. The last setting wins.
func logindKills(cgroup string, confs []string) bool {
	if !sessionScope.MatchString(cgroup) {
		return false
	}
	kill := false
	for _, conf := range confs {
		inLogin := false
		for _, line := range strings.Split(conf, "\n") {
			line = strings.TrimSpace(line)
			switch {
			case line == "" || line[0] == '#' || line[0] == ';':
			case line[0] == '[':
				inLogin = line == "[Login]"
			case inLogin:
				key, val, ok := strings.Cut(line, "=")
				if !ok || strings.TrimSpace(key) != "KillUserProcesses" {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(val)) {
				case "yes", "true", "on", "1":
					kill = true
				case "no", "false", "off", "0", "":
					kill = false
				}
			}
		}
	}
	return kill
}
