package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type check struct {
	name, want, got string
	ok              bool
}

func (b *bench) checks() []check {
	var peak int64
	for _, p := range b.phases {
		peak = max(peak, p.peakRSS)
	}
	wantTokens := b.opt.context - maxTokens - 2*stopBelowSpare
	problems := "none"
	if len(b.problems) > 0 {
		problems = fmt.Sprintf("%d, see below", len(b.problems))
	}
	out := []check{
		{"Largest request", fmt.Sprintf("at least %d tokens", wantTokens), fmt.Sprintf("%d tokens", b.maxRequest), b.maxRequest >= wantTokens},
		{"Compactions", fmt.Sprintf("at least %d", b.opt.compactions), fmt.Sprint(b.compactions), b.compactions >= b.opt.compactions},
		{"Highest memory use", fmt.Sprintf("at most %.0f MB", b.opt.maxRSSMB), fmt.Sprintf("%.1f MB", mb(peak)), mb(peak) <= b.opt.maxRSSMB},
	}
	if runtime.GOOS != "windows" {
		c := check{"CPU of the idle TUI", fmt.Sprintf("at most %.1f%%", b.opt.maxIdleCPU), "not measured", false}
		if b.tuiRun != nil {
			c.got, c.ok = fmt.Sprintf("%.2f%%", b.tuiRun.idleCPU), b.tuiRun.idleCPU <= b.opt.maxIdleCPU
		}
		out = append(out, c)
	}
	return append(out, check{"Problems", "none", problems, len(b.problems) == 0})
}

func (b *bench) report() (bool, error) {
	checks := b.checks()
	passed := !slices.ContainsFunc(checks, func(c check) bool { return !c.ok })
	var s strings.Builder
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(&s, format+"\n", args...) }

	line("# gohome performance report: %s\n", verdict(passed))
	line("| | |\n|---|---|")
	line("| gohome | %s |", b.version)
	line("| Machine | %s, %s/%s, %d CPUs |", b.host, runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	line("| Model config | %s (%s, %s) |", b.modelName, b.model.ModelName, b.model.Wire)
	line("| Context window | %d tokens |", b.opt.context)
	line("| Started | %s |", b.started.Format(time.RFC3339))
	line("| Duration | %s |", time.Since(b.started).Round(time.Second))
	line("| Retried requests | %d |", b.retries)
	line("| Refused tool calls | %d (the model may only use read) |", b.refused)

	line("\n## Checks\n\n| Check | Wanted | Measured | Result |\n|---|---|---|---|")
	for _, c := range checks {
		line("| %s | %s | %s | %s |", c.name, c.want, c.got, verdict(c.ok))
	}
	if len(b.problems) > 0 {
		line("\n## Problems\n")
		for _, p := range b.problems {
			line("- %s", p)
		}
	}

	if len(b.notices) > 0 {
		line("\n## Notices from gohome\n")
		for _, n := range b.notices {
			line("- %s", strings.Join(strings.Fields(n), " "))
		}
	}

	line("\n## Phases\n\nCPU is in percent of one core.\n")
	line("| Phase | Time | CPU time | CPU | Highest memory | Memory at the end | Written |\n|---|---|---|---|---|---|---|")
	for _, p := range b.phases {
		line("| %s | %s | %.2f s | %.2f%% | %.1f MB | %.1f MB | %.2f MB |", p.name, p.took.Round(time.Second),
			p.cpu.Seconds(), p.cpuPercent(), mb(p.peakRSS), mb(p.endRSS), mb(p.written))
	}
	if path, err := b.sessionFile(); err == nil {
		if st, err := os.Stat(path); err == nil {
			line("\nSession file: %.2f MB.", mb(st.Size()))
		}
	}
	if runtime.GOOS == "windows" {
		line("\nOn Windows, \"Written\" also counts what gohome sends to this tool through pipes.")
	}
	if t := b.tuiRun; t != nil {
		line("\n## TUI with the full context\n\n| | Time | CPU time |\n|---|---|---|")
		line("| Open the session | %.2f s | %.2f s |", t.load.Seconds(), t.loadCPU.Seconds())
		line("| Scroll %d pages | | %.2f s (%.1f ms for a page) |", t.scrollKeys, t.scrollCPU.Seconds(),
			float64(t.scrollCPU.Milliseconds())/float64(t.scrollKeys))
		line("| One reply | %.1f s | %.2f s |", t.reply.Seconds(), t.replyCPU.Seconds())
	}

	line("\n## Steps\n\nEach step reads one file. The time is mostly the model.\n")
	line("| Phase | Context | Time | gohome CPU | Memory | |\n|---|---|---|---|---|---|")
	for _, st := range b.steps {
		note := ""
		if st.compaction {
			note = "compacted"
		}
		line("| %s | %d | %.1f s | %d ms | %.1f MB | %s |", st.phase, st.tokens, st.took.Seconds(), st.cpu.Milliseconds(), mb(st.rss), note)
	}

	path := filepath.Join(b.dir, "report.md")
	fmt.Printf("\n%s\nReport: %s\n", s.String(), path)
	return passed, os.WriteFile(path, []byte(s.String()), 0o600)
}

func verdict(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func (b *bench) sessionFile() (string, error) {
	if b.sessionID == "" {
		return "", fmt.Errorf("no session was started")
	}
	found, err := filepath.Glob(filepath.Join(b.home, ".gohome", "sessions", "*", "*-"+b.sessionID+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		return "", fmt.Errorf("found %d session files for %q", len(found), b.sessionID)
	}
	return found[0], nil
}
