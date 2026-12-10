package tui_test

// Headless nodes have no screen: headless mode has no TUI.
func fcHeadlessNodes() ([]fcNode, []fcEdge) {
	nodes := []fcNode{
		{ID: "hl_run", Area: "headless", Label: "Headless run: no TUI; Ctrl+C or SIGTERM cancels", Anchor: "cmd/gohome.runHeadless"},
		{ID: "hl_policy", Area: "headless", Label: "Policy: deny by default, yolo with --yolo, or --approve; --auto not allowed; ask needs --prompt -", Anchor: "cmd/gohome.resolveApprove"},
		{ID: "hl_mode", Area: "headless", Label: "--prompt - ?", Anchor: "cmd/gohome.runHeadless"},
		{ID: "hl_single", Area: "headless", Label: "Single prompt: run once, print the final reply (or every event with --verbose)", Anchor: "internal/headless.NewFrontend"},
		{ID: "hl_jsonl", Area: "headless", Label: "JSONL over stdin/stdout: one run per user_message until EOF or exit, with the same input loop as the TUI", Anchor: "internal/headless.NewInteractiveFrontend"},
		{ID: "hl_events", Area: "headless", Label: "Events written as JSON lines; tool_refused counted. Not verbose: denied calls and notices (retries, compaction) go to stderr unless --silent", Anchor: "internal/headless.(*Frontend).Emit"},
		{ID: "hl_approval", Area: "headless", Label: "Approval request from the guard", Anchor: "internal/headless.(*Frontend).RequestApproval"},
		{ID: "hl_config", Area: "headless", Label: "Config write and policy is not ask: refuse", Anchor: "internal/headless.(*Frontend).RequestApproval"},
		{ID: "hl_sudo", Area: "headless", Label: "Password-only: use GOHOME_SUDO_PASSWORD, else refuse (ask asks the caller)", Anchor: "cmd/gohome.takeSudoPasswordEnv"},
		{ID: "hl_deny", Area: "headless", Label: "deny: refuse every call that needs approval", Anchor: "internal/headless.(*Frontend).RequestApproval", Covers: []string{"policy:deny"}},
		{ID: "hl_yolo", Area: "headless", Label: "yolo: allow (sudo without a password is refused)", Anchor: "internal/headless.(*Frontend).RequestApproval", Covers: []string{"policy:yolo"}},
		{ID: "hl_auto", Area: "headless", Label: "auto: classifier allows safe calls; flagged calls refused with the reason", Anchor: "internal/headless.(*Frontend).RequestApproval", Covers: []string{"policy:auto"}},
		{ID: "hl_ask", Area: "headless", Label: "ask: write approval_request, wait for approval_response (allow, deny, deny_stop); user_message lines queue", Anchor: "internal/headless.(*Frontend).askCaller", Covers: []string{"policy:ask"}},
		{ID: "hl_exit", Area: "headless", Label: "Exit code: interrupted, error, some calls refused, or ok", Anchor: "cmd/gohome.headlessExitCode"},
	}
	edges := []fcEdge{
		{"st_split", "hl_run", "yes: headless"},
		{"hl_run", "hl_mode", ""},
		{"hl_mode", "hl_jsonl", "yes"},
		{"hl_mode", "hl_single", "no"},
		{"hl_single", "r_attach", ""},
		{"hl_jsonl", "r_attach", "user_message"},
		{"r_start", "hl_events", "events"},
		{"g_prompt", "hl_approval", "headless"},
		{"g_sudo", "hl_approval", "headless"},
		{"hl_policy", "hl_approval", ""},
		{"hl_approval", "hl_config", "config write"},
		{"hl_approval", "hl_sudo", "password only"},
		{"hl_approval", "hl_deny", "deny"},
		{"hl_approval", "hl_yolo", "yolo"},
		{"hl_approval", "hl_auto", "auto"},
		{"hl_approval", "hl_ask", "ask"},
		{"hl_sudo", "g_sudo_result", "password from env"},
		{"hl_sudo", "g_refuse", "no password"},
		{"hl_yolo", "g_refuse", "sudo without a password"},
		{"hl_config", "g_refuse", ""},
		{"hl_deny", "g_refuse", ""},
		{"hl_auto", "g_refuse", ""},
		{"hl_yolo", "g_once", "allow"},
		{"hl_ask", "g_once", "allow"},
		{"hl_ask", "g_denied_continue", "deny"},
		{"hl_ask", "g_denied", "deny_stop"},
		{"hl_single", "hl_exit", "run done"},
		{"hl_jsonl", "hl_exit", "EOF or exit"},
	}
	return nodes, edges
}
