package lexers_test

// These tests compare the copy with chroma's own lexers package. They fail
// after a chroma upgrade until update.sh is run.

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	upstream "github.com/alecthomas/chroma/v2/lexers"
	"github.com/jhyoong/GoHome/gohome/internal/lexers"
)

// raceEnabled is set by race_test.go.
var raceEnabled bool

func skipUnderRace(t *testing.T) {
	if raceEnabled {
		t.Skip("too slow under -race; run without -race")
	}
}

// sample mixes several languages, so each lexer meets some input it knows
// and some it does not.
const sample = `#!/bin/bash
# a comment
set -euo pipefail
for f in *.go; do echo "$f" | grep -c 'x' >/dev/null; done
package main

import "fmt"

func main() {
	fmt.Println("hi", 42, 3.14, 'r', []int{1, 2})
}
def greet(name: str) -> None:
    print(f"hello {name}")  # python
<!DOCTYPE html>
<html><head><style>body { color: #fff; margin: 0 }</style>
<script>const x = [1, 2, 3].map(n => n * 2); // js</script></head>
<body class="a">Text &amp; more {{ .Value }}</body></html>
{"key": [true, null, 1.5e3], "s": "v\n"}
key: value
list:
  - item
SELECT id, name FROM users WHERE id = 1; -- sql
int main(void) { /* c */ return 0; }
<?php echo $x; ?>
<?xml version="1.0"?><root attr='1'/>
diff --git a/x b/x
@@ -1 +1 @@
-old
+new
# Heading

- item **bold** and ` + "`code`" + `

` + "```go\nx := 1\n```" + `
[section]
name = "value"
`

func TestRegistryMatchesUpstream(t *testing.T) {
	got, want := lexers.GlobalLexerRegistry.Lexers, upstream.GlobalLexerRegistry.Lexers
	if len(got) != len(want) {
		t.Fatalf("%d lexers, upstream has %d", len(got), len(want))
	}
	// Config holds the name, aliases, file names and MIME types.
	for i := range want {
		if g, w := got[i].Config(), want[i].Config(); !reflect.DeepEqual(g, w) {
			t.Errorf("lexer %d: config\n%+v\nwant\n%+v", i, g, w)
		}
	}
	for _, name := range upstream.Names(true) {
		if g, w := lexerName(lexers.Get(name)), lexerName(upstream.Get(name)); g != w {
			t.Errorf("Get(%q) = %q, upstream %q", name, g, w)
		}
	}
}

func TestTokensMatchUpstream(t *testing.T) {
	skipUnderRace(t)
	for _, want := range upstream.GlobalLexerRegistry.Lexers {
		name := want.Config().Name
		t.Run(name, func(t *testing.T) {
			got := lexers.Get(name)
			if lexerName(got) != name {
				t.Fatalf("Get(%q) = %q", name, lexerName(got))
			}
			assertSameTokens(t, got, want, sample)
		})
	}
}

// TestChromaSamplesMatchUpstream tokenises chroma's own test samples, read
// from lexers/testdata in the module cache, the way chroma's tests pick the
// lexer: the folder name, or the file name up to its first dot.
func TestChromaSamplesMatchUpstream(t *testing.T) {
	skipUnderRace(t)
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/alecthomas/chroma/v2").Output()
	if err != nil {
		t.Skipf("cannot find chroma in the module cache: %v", err)
	}
	dir := filepath.Join(strings.TrimSpace(string(out)), "lexers", "testdata")
	top, err := filepath.Glob(filepath.Join(dir, "*.actual"))
	if err != nil {
		t.Fatal(err)
	}
	nested, err := filepath.Glob(filepath.Join(dir, "*", "*.actual"))
	if err != nil {
		t.Fatal(err)
	}
	if len(top) == 0 {
		t.Fatalf("no samples in %s", dir)
	}
	for _, path := range append(top, nested...) {
		rel, _ := filepath.Rel(dir, path)
		name := strings.Split(filepath.Base(rel), ".")[0]
		if d := filepath.Dir(rel); d != "." {
			name = d
		}
		if name == "analysis" {
			continue // samples for the text analysers, not for tokenising
		}
		t.Run(filepath.ToSlash(rel), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got, want := lexers.Get(name), upstream.Get(name)
			if want == nil || lexerName(got) != lexerName(want) {
				t.Fatalf("Get(%q) = %q, upstream %q", name, lexerName(got), lexerName(want))
			}
			assertSameTokens(t, got, want, string(data))
		})
	}
}

func lexerName(l chroma.Lexer) string {
	if l == nil {
		return "<nil>"
	}
	return l.Config().Name
}

// firstTokens tokenises text but stops after a limit, because some lexers
// never finish. Upstream's JSONata lexer, for one, emits empty tokens forever
// at a character none of its rules match, such as "|".
func firstTokens(l chroma.Lexer, text string) ([]chroma.Token, error) {
	it, err := l.Tokenise(nil, text)
	if err != nil {
		return nil, err
	}
	limit := 4*len(text) + 100
	var out []chroma.Token
	for tok := it(); tok != chroma.EOF && len(out) < limit; tok = it() {
		out = append(out, tok)
	}
	return out, nil
}

func assertSameTokens(t *testing.T, got, want chroma.Lexer, text string) {
	t.Helper()
	gotTokens, gotErr := firstTokens(got, text)
	wantTokens, wantErr := firstTokens(want, text)
	if gotErr != nil || wantErr != nil {
		t.Fatalf("error %v, upstream %v", gotErr, wantErr)
	}
	for i := range min(len(gotTokens), len(wantTokens)) {
		if gotTokens[i] != wantTokens[i] {
			t.Fatalf("token %d is %v, upstream %v", i, gotTokens[i], wantTokens[i])
		}
	}
	if len(gotTokens) != len(wantTokens) {
		t.Errorf("%d tokens, upstream %d", len(gotTokens), len(wantTokens))
	}
}
