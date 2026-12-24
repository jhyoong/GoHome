package guard

import (
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
)

type DenylistFile struct {
	Shell []string `json:"shell"`
}

type Denylist struct {
	substring []substringEntry
	regex     []*regexp.Regexp
}

type substringEntry struct {
	original string
	squeezed string
}

var spaceRun = regexp.MustCompile(`[ \t]+`)

func squeeze(s string) string {
	return spaceRun.ReplaceAllString(s, " ")
}

func CompileDenylist(file DenylistFile) (*Denylist, error) {
	dl := &Denylist{}

	for _, entry := range file.Shell {
		if pattern, ok := strings.CutPrefix(entry, "regex:"); ok {
			re, err := regexp.Compile(pattern)
			if err != nil {
				slog.Warn("guard: skipping invalid denylist regex", "pattern", entry, "error", err)
				continue
			}
			dl.regex = append(dl.regex, re)
		} else {
			dl.substring = append(dl.substring, substringEntry{original: entry, squeezed: squeeze(entry)})
		}
	}

	return dl, nil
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
