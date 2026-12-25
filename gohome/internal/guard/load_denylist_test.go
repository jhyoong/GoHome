package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeIfSet(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func requireWarnings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("warnings = %q, want %d with %q", got, len(want), want)
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("warning %d = %q, want it to contain %q", i, got[i], want[i])
		}
	}
}

func TestLoadDenylist(t *testing.T) {
	const builtIn, custom, project = "rm -rf /", "run custom-danger now", "project-danger"
	cases := []struct {
		name            string
		global, project string
		denied, allowed []string
		warnings        []string
	}{
		{"both missing", "", "", []string{builtIn}, []string{custom}, nil},
		{"global replaces the defaults", `{"shell":["custom-danger"]}`, "", []string{custom}, []string{builtIn}, nil},
		{"project adds to the defaults", "", `{"shell":["project-danger"]}`, []string{builtIn, project}, nil, nil},
		{"both are merged", `{"shell":["custom-danger"]}`, `{"shell":["project-danger"]}`, []string{custom, project}, []string{builtIn}, nil},

		{"global malformed", "{bad json", "", []string{builtIn}, nil, []string{"the built-in patterns are used: GLOBAL: invalid character"}},
		{"global empty", " ", "", []string{builtIn}, nil, []string{"the built-in patterns are used: GLOBAL: unexpected end"}},
		{"global null", "null", "", []string{builtIn}, nil, []string{`GLOBAL has no "shell" list, the built-in patterns are used`}},
		{"global without a list", "{}", "", []string{builtIn}, nil, []string{`GLOBAL has no "shell" list, the built-in patterns are used`}},
		{"global null list", `{"shell":null}`, "", []string{builtIn}, nil, []string{`GLOBAL has no "shell" list`}},
		{"global list of a wrong type", `{"shell":"custom-danger"}`, "", []string{builtIn}, nil, []string{"the built-in patterns are used: GLOBAL: "}},
		{"global misspelled key", `{"Shel":["custom-danger"]}`, "", []string{builtIn}, []string{custom},
			[]string{`GLOBAL: unknown key "Shel"`, `GLOBAL has no "shell" list`}},
		{"global unknown key beside the list", `{"shel":["project-danger"],"shell":["custom-danger"]}`, "",
			[]string{custom}, []string{builtIn, project}, []string{`GLOBAL: unknown key "shel"`}},
		{"global key in two cases", `{"Shell":["custom-danger"],"shell":["project-danger"]}`, "", []string{custom, project}, []string{builtIn}, nil},
		{"global turned off", `{"shell":[]}`, "", nil, []string{builtIn}, nil},
		{"global turned off, project adds", `{"shell":[]}`, `{"shell":["project-danger"]}`, []string{project}, []string{builtIn}, nil},
		{"global with one bad regex", `{"shell":["regex:[bad","custom-danger"]}`, "", []string{custom}, []string{builtIn},
			[]string{`denylist entry "regex:[bad" skipped: `}},
		{"global with only a bad regex", `{"shell":["regex:[bad"]}`, "", []string{builtIn}, nil,
			[]string{`denylist entry "regex:[bad" skipped: `, "GLOBAL has no valid entry, the built-in patterns are used"}},

		{"global with an empty entry", `{"shell":["","custom-danger"]}`, "", []string{custom}, []string{builtIn, "ls -la"}, []string{`denylist entry "" skipped: it is empty`}},
		{"global with only empty entries", `{"shell":["",null," ","regex:"]}`, "", []string{builtIn}, []string{"ls -la"},
			[]string{`entry "" skipped`, `entry "" skipped`, `entry " " skipped`, `entry "regex:" skipped`, "GLOBAL has no valid entry, the built-in patterns are used"}},
		{"project with an empty entry", "", `{"shell":[""]}`, []string{builtIn}, []string{"ls -la"}, []string{`denylist entry "" skipped: it is empty`}},

		{"project malformed", `{"shell":["custom-danger"]}`, "{bad json", []string{custom}, []string{builtIn}, []string{"it adds nothing: PROJECT: invalid character"}},
		{"project without a list", "", "{}", []string{builtIn}, nil, []string{`PROJECT has no "shell" list, it adds nothing`}},
		{"project cannot turn it off", "", `{"shell":[]}`, []string{builtIn}, nil, nil},
		{"project with a bad regex", "", `{"shell":["regex:[bad","project-danger"]}`, []string{builtIn, project}, nil, []string{`denylist entry "regex:[bad" skipped: `}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			globalPath := writeIfSet(t, dir, "global.json", tc.global)
			projectPath := writeIfSet(t, dir, "project.json", tc.project)
			dl := LoadDenylist(globalPath, projectPath)
			for cmd, want := range denials(tc.denied, tc.allowed) {
				if matched, _ := dl.Denies("shell", shellInput(cmd)); matched != want {
					t.Errorf("Denies(%q) = %v, want %v", cmd, matched, want)
				}
			}
			names := strings.NewReplacer("GLOBAL", globalPath, "PROJECT", projectPath)
			var want []string
			for _, w := range tc.warnings {
				want = append(want, names.Replace(w))
			}
			requireWarnings(t, dl.Warnings(), want)
		})
	}
}

func denials(denied, allowed []string) map[string]bool {
	out := map[string]bool{}
	for _, cmd := range denied {
		out[cmd] = true
	}
	for _, cmd := range allowed {
		out[cmd] = false
	}
	return out
}

func TestLoadDenylist_Unreadable(t *testing.T) {
	dir := t.TempDir()
	dl := LoadDenylist(dir, filepath.Join(dir, "none.json"))
	if matched, _ := dl.Denies("shell", shellInput("rm -rf /")); !matched {
		t.Error("the built-in patterns must stay when the global file cannot be read")
	}
	requireWarnings(t, dl.Warnings(), []string{"the built-in patterns are used: " + dir + ": "})
}

func TestLoadDenylist_MissingDirs(t *testing.T) {
	dir := t.TempDir()
	dl := LoadDenylist(
		filepath.Join(dir, "global", "denylist.json"),
		filepath.Join(dir, "project", "denylist.json"),
	)
	if matched, _ := dl.Denies("shell", shellInput("rm -rf /")); !matched {
		t.Error("expected defaults to deny 'rm -rf /'")
	}
	requireWarnings(t, dl.Warnings(), nil)
}

func TestDenylistWarningHasNoControlCharacters(t *testing.T) {
	dl := CompileDenylist([]string{"regex:[\x1b\u202e"})
	requireWarnings(t, dl.Warnings(), []string{`denylist entry "regex:[\x1b\u202e" skipped: missing closing ]`})
	if strings.ContainsAny(dl.Warnings()[0], "\x1b\u202e") {
		t.Errorf("warning = %q, want the characters escaped", dl.Warnings()[0])
	}
}
