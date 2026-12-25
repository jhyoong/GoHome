package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"regexp/syntax"
	"strings"
)

type Denylist struct {
	substring []substringEntry
	regex     []*regexp.Regexp
	warnings  []string
}

type substringEntry struct {
	original string
	squeezed string
}

var spaceRun = regexp.MustCompile(`[ \t]+`)

func squeeze(s string) string {
	return spaceRun.ReplaceAllString(s, " ")
}

func CompileDenylist(entries []string) *Denylist {
	dl := &Denylist{}
	dl.add(entries)
	return dl
}

func (d *Denylist) add(entries []string) {
	for _, entry := range entries {
		if strings.TrimSpace(strings.TrimPrefix(entry, "regex:")) == "" {
			d.warn(fmt.Sprintf("denylist entry %q skipped: it is empty", entry))
			continue
		}
		if pattern, ok := strings.CutPrefix(entry, "regex:"); ok {
			re, err := regexp.Compile(pattern)
			if err != nil {
				d.warn(fmt.Sprintf("denylist entry %q skipped: %s", entry, regexProblem(err)))
				continue
			}
			d.regex = append(d.regex, re)
		} else {
			d.substring = append(d.substring, substringEntry{original: entry, squeezed: squeeze(entry)})
		}
	}
}

func regexProblem(err error) string {
	var se *syntax.Error
	if errors.As(err, &se) {
		return se.Code.String()
	}
	return "invalid regex"
}

func (d *Denylist) empty() bool { return len(d.substring)+len(d.regex) == 0 }

func (d *Denylist) warn(text string) {
	slog.Warn("guard: " + text)
	d.warnings = append(d.warnings, text)
}

func (d *Denylist) Denies(tool string, inputJSON []byte) (bool, string) {
	if tool != "shell" {
		return false, ""
	}

	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(inputJSON, &args); err != nil {
		return false, ""
	}

	cmd := squeeze(args.Command)

	for _, sub := range d.substring {
		if strings.Contains(cmd, sub.squeezed) {
			return true, sub.original
		}
	}

	for _, re := range d.regex {
		if re.MatchString(cmd) {
			return true, "regex:" + re.String()
		}
	}

	return false, ""
}

func (d *Denylist) Warnings() []string { return d.warnings }
