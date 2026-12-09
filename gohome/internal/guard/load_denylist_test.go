package guard

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeDenylistFile(t *testing.T, path string, df DenylistFile) {
	t.Helper()
	data, err := json.Marshal(df)
	if err != nil {
		t.Fatalf("writeDenylistFile: marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writeDenylistFile: write: %v", err)
	}
}

func TestLoadDenylist(t *testing.T) {
	type check struct {
		cmd    string
		denied bool
		why    string
	}
	cases := []struct {
		name string
		// global and project are file contents; nil means the file is missing,
		// a string is written as raw (malformed) content.
		global, project any
		checks          []check
	}{
		{"both missing uses defaults", nil, nil, []check{
			{"rm -rf /", true, "defaults deny rm -rf /"},
		}},
		{"global exists replaces defaults", DenylistFile{Shell: []string{"custom-danger"}}, nil, []check{
			{"run custom-danger now", true, "user pattern denies"},
			{"mkfs", false, "defaults are replaced when a user file exists"},
		}},
		// A project denylist adds to the built-in defaults when there is no
		// global file. It must never replace them.
		{"project only adds to defaults", nil, DenylistFile{Shell: []string{"project-danger"}}, []check{
			{"project-danger", true, "project pattern denies"},
			{"rm -rf /", true, "built-in defaults stay active with a project file"},
		}},
		{"both exist merged", DenylistFile{Shell: []string{"global-bad"}}, DenylistFile{Shell: []string{"project-bad"}}, []check{
			{"global-bad", true, "global pattern denies"},
			{"project-bad", true, "project pattern denies"},
		}},
		{"malformed json treated as absent", "{bad json", nil, []check{
			{"rm -rf /", true, "defaults apply when the file is malformed"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := make([]string, 2)
			for i, content := range []any{tc.global, tc.project} {
				paths[i] = filepath.Join(dir, fmt.Sprintf("file%d.json", i))
				switch v := content.(type) {
				case DenylistFile:
					writeDenylistFile(t, paths[i], v)
				case string:
					if err := os.WriteFile(paths[i], []byte(v), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			dl, err := LoadDenylist(paths[0], paths[1])
			if err != nil {
				t.Fatalf("LoadDenylist: %v", err)
			}
			for _, c := range tc.checks {
				if matched, _ := dl.Denies("shell", shellInput(c.cmd)); matched != c.denied {
					t.Errorf("Denies(%q) = %v, want %v (%s)", c.cmd, matched, c.denied, c.why)
				}
			}
		})
	}
}

// Missing files in missing directories are not an error.
func TestLoadDenylist_MissingDirs(t *testing.T) {
	dir := t.TempDir()
	dl, err := LoadDenylist(
		filepath.Join(dir, "global", "denylist.json"),
		filepath.Join(dir, "project", "denylist.json"),
	)
	if err != nil {
		t.Fatalf("LoadDenylist: %v", err)
	}
	if matched, _ := dl.Denies("shell", shellInput("rm -rf /")); !matched {
		t.Error("expected defaults to deny 'rm -rf /'")
	}
}
