package guard

import "testing"

func TestCompileDenylist(t *testing.T) {
	const substring, regex, spaced = "rm -rf /", `regex:>\s*/dev/sd[a-z]`, "danger  now"
	dl := CompileDenylist([]string{"regex:[invalid", substring, regex, spaced})
	for _, tc := range []struct{ tool, input, want string }{
		{"shell", string(shellInput("rm -rf /")), substring},
		{"shell", string(shellInput("echo foo && rm -rf /")), substring},
		{"shell", string(shellInput("cat file | xargs rm -rf /")), substring},
		{"shell", string(shellInput("echo hello; rm -rf / ; echo done")), substring},
		{"shell", string(shellInput("echo x > /dev/sda")), regex},
		{"shell", string(shellInput("echo x >  /dev/sdz")), regex},
		{"shell", string(shellInput("danger now")), spaced},
		{"shell", string(shellInput("danger   now")), spaced},
		{"shell", string(shellInput("danger\t now")), spaced},
		{"shell", string(shellInput("ls -la")), ""},
		{"shell", string(shellInput("cat /dev/sda")), ""},
		{"shell", "not json", ""},
		{"write", `{"command":"rm -rf /","path":"rm -rf /"}`, ""},
	} {
		if matched, pattern := dl.Denies(tc.tool, []byte(tc.input)); matched != (tc.want != "") || pattern != tc.want {
			t.Errorf("Denies(%s, %s) = %v, %q, want %q", tc.tool, tc.input, matched, pattern, tc.want)
		}
	}
	wantDenied(t, CompileDenylist(nil), false, "rm -rf /")
}
