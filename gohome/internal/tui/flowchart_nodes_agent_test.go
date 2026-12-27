package tui_test

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

const (
	fcShellIn  = `{"command":"go test ./parser/"}`
	fcShellOut = "--- FAIL: TestParseEmpty (0.00s)\n    parser_test.go:42: got 1 token, want 0\nFAIL"
)

func fcAgentNodes() ([]fcNode, []fcEdge) {
	call := agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "shell", InputJSON: fcShellIn}
	result := func(content string, isErr bool) agent.Event {
		return agent.Event{Kind: agent.EventToolResult, ToolCallID: "t1",
			Result: &agent.ToolResult{ToolUseID: "t1", Content: content, IsError: isErr, Duration: 1200 * time.Millisecond}}
	}
	refusedText := "command denied by the built-in denylist"
	refusedCall := agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "shell", InputJSON: `{"command":"rm -rf /"}`}

	nodes := []fcNode{
		{ID: "r_attach", Area: "agent_loop", Label: "Message text has image paths, or the input has prepared images: each is processed (a prepared one is only saved) and attached; a failure shows a notice and the message still sends", Anchor: "internal/agent.(*Agent).AddUserMessage",
			Covers: []string{"agent-event:user_images"}},
		{ID: "r_start", Area: "agent_loop", Label: "Run starts: session marked busy", Anchor: "internal/agent.(*Agent).run"},
		{ID: "r_dir_reset", Area: "agent_loop", Label: "Restored shell folder is outside the project and shellAllowCdOutsideProject is off: back to the project folder, with a notice", Anchor: "internal/tools.ResetOutsideDir"},
		{ID: "r_resume", Area: "agent_loop", Label: "Resume a parked session: take up the last reply at its parked call, with the results saved before it. Nothing is sent to the model first; a cancel is recorded, never cut from the history", Anchor: "internal/agent.(*Agent).ResumeParked"},
		{ID: "r_refuse_parked", Area: "agent_loop", Label: "Message or compaction while a call still waits, because its approval could not be saved: not sent. The text goes back to the user, with an error that says to open the session again", Anchor: "internal/agent.(*Agent).RefuseWhileParked"},
		{ID: "r_sending", Area: "agent_loop", Label: "Emit sending, call Turn (spinner: Sending · <elapsed>; each step's time counts from its start)", Anchor: "internal/agent.(*Agent).request", Covers: []string{"agent-event:sending"},
			Screen: &fcScreen{Marker: "Sending · 0.0s", Build: fcEvents(agent.Event{Kind: agent.EventSending})}},
		{ID: "t_client", Area: "agent_loop", Label: "No model client configured: error", Anchor: "internal/agent.ErrNoClient"},
		{ID: "t_stream", Area: "agent_loop", Label: "Open the stream (HTTP with retries)", Anchor: "internal/llm/common.StreamRequest"},
		{ID: "t_retry", Area: "agent_loop", Label: "Connection error, 409, 429 or 5xx (not 504 or 524): retry while the model's retry policy allows (maxRetries, -1 means no limit); other 4xx: fail", Anchor: "internal/llm/common.RetryableStatus"},
		{ID: "t_image_rejected", Area: "agent_loop", Label: "Other 4xx answer (not 401, 403, 404 or 408) to a request with images: send it once more with each image as text ([image not sent: <source>]). If the server takes that: one notice, and later requests for this model in this session send images as text (reset on a model switch or new session). If not, images stay on and the error is shown", Anchor: "internal/agent.imagesRejectedNotice",
			Screen: &fcScreen{Marker: "The server rejected the request with images", Build: fcEvents(agent.Event{Kind: agent.EventNotice, Notice: "The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images."})}},
		{ID: "t_images_off", Area: "agent_loop", Label: "Images turned off for this model after a rejection: each image in the request is sent as text; the history keeps the images", Anchor: "internal/llm/common.WithoutImages"},
		{ID: "t_header_timeout", Area: "agent_loop", Label: "No response headers within headerTimeoutMs (default 5 min): fail at once, never retried, because the server may still be working on the prompt", Anchor: "internal/llm/common.ErrHeaderTimeout"},
		{ID: "t_server_timeout", Area: "agent_loop", Label: "The server or a proxy reports a timeout (408, 504 or 524, also in an error inside the stream; timeout_error; a LiteLLM timeout): fail at once, never retried, because the server may still be working on the prompt", Anchor: "internal/llm/common.ErrServerTimeout"},
		{ID: "t_retry_notice", Area: "agent_loop", Label: "Show a retry notice and a spinner countdown (Retrying (n/max) in <time> · <reason>, then Sending (retry n/max) · <elapsed>), then wait (the fixed or exponential delay, or Retry-After if that is longer); Esc cancels the wait", Anchor: "internal/agent.(*Agent).retryNotice", Covers: []string{"agent-event:retrying"},
			Screen: &fcScreen{Marker: "Retrying (2/3) in 0.5s · attempt 2: dial tcp", Build: fcEvents(
				agent.Event{Kind: agent.EventSending},
				agent.Event{Kind: agent.EventNotice, Notice: "Retry 2/3 in 500ms: attempt 2: dial tcp 127.0.0.1:8080: connect: connection refused"},
				agent.Event{Kind: agent.EventRetrying, RetryAttempt: 2, RetryMax: 3, RetryDelay: 500 * time.Millisecond, ErrMessage: "attempt 2: dial tcp 127.0.0.1:8080: connect: connection refused"})}},
		{ID: "t_events", Area: "agent_loop", Label: "Read stream events", Anchor: "internal/agent.(*Agent).readReply"},
		{ID: "t_text", Area: "agent_loop", Label: "Text delta: stream the reply (spinner: Generating · <elapsed> · first token <time since sending>)", Anchor: "internal/agent.(*Agent).readReply",
			Covers: []string{"llm-event:text_delta", "block:text", "agent-event:token_delta"},
			Screen: &fcScreen{Marker: "Looking at parser_test.go", Build: fcEvents(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Looking at parser_test.go first."})}},
		{ID: "t_think", Area: "agent_loop", Label: "Thinking delta: stream the thinking (spinner: Thinking · <elapsed>)", Anchor: "internal/agent.(*Agent).readReply",
			Covers: []string{"llm-event:thinking_delta", "block:thinking", "agent-event:thinking_delta"},
			Screen: &fcScreen{Marker: "returns an EOF token", Build: fcEvents(agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "The empty input case probably returns an EOF token."})}},
		{ID: "t_think_done", Area: "agent_loop", Label: "Thinking done: keep the signature", Anchor: "internal/agent.(*Agent).readReply",
			Covers: []string{"llm-event:thinking_done", "agent-event:thinking_done"}},
		{ID: "t_redacted", Area: "agent_loop", Label: "Redacted thinking: kept for the API, not shown", Anchor: "internal/agent.(*Agent).readReply",
			Covers: []string{"llm-event:redacted_thinking", "block:redacted_thinking"}},
		{ID: "t_image", Area: "agent_loop", Label: "User or tool image: sent as base64 from the saved copy; a missing copy is sent as text", Anchor: "internal/llm/common.(ImageRef).Data",
			Covers: []string{"block:image"}},
		{ID: "t_toolcall", Area: "agent_loop", Label: "Tool call complete: shown as pending; invalid JSON is marked", Anchor: "internal/agent.(*Agent).readReply",
			Covers: []string{"llm-event:tool_call_done", "block:tool_use", "agent-event:tool_call_done"},
			Screen: &fcScreen{Marker: "└ running", Build: fcEvents(call)}},
		{ID: "t_early_retry", Area: "agent_loop", Label: "Overloaded or transient server error, or stream ended early, before the first stream event: the client sends the request again while the retry policy allows; HTTP and stream retries share one count (both wires; replies, compaction and the classifier)", Anchor: "internal/llm/common.RetryableStreamError"},
		{ID: "t_idle", Area: "agent_loop", Label: "No bytes for idleTimeoutMs (default 5 min): idle timeout error, never retried", Anchor: "internal/llm/common.ErrStreamIdle"},
		{ID: "t_error", Area: "agent_loop", Label: "Stream error: shown, the run fails", Anchor: "internal/agent.(*Agent).Turn",
			Covers: []string{"llm-event:error", "agent-event:error"},
			Screen: &fcScreen{Marker: "http 401: invalid api key", Build: fcEvents(agent.Event{Kind: agent.EventError, Err: errors.New("http 401: invalid api key")})}},
		{ID: "t_cut", Area: "agent_loop", Label: "Stream closed without turn_done, or body cut off before it ended (unexpected EOF): stream ended early", Anchor: "internal/llm/common.ErrStreamEndedEarly"},
		{ID: "t_half", Area: "agent_loop", Label: "End marker after a broken reply ([DONE] with no finish_reason and no content or half a tool call, or message_stop with half a tool call): error that says what was missing, never retried", Anchor: "internal/llm/openai.(*translator).missingAtDone"},
		{ID: "t_not_stream", Area: "agent_loop", Label: "200 reply with content type text/html, or with text but no line of an event stream (a login page, a plain JSON reply): error with the content type and the first 200 bytes without control characters, never retried; reading stops after 4 KB", Anchor: "internal/llm/common.replyExcerpt"},
		{ID: "t_done", Area: "agent_loop", Label: "Turn done: save the reply, emit usage and turn stats", Anchor: "internal/agent.(*Agent).finishReply",
			Covers: []string{"llm-event:turn_done", "agent-event:turn_done", "agent-event:usage_updated"},
			Screen: &fcScreen{Marker: "TPS |", Build: fcEvents(
				agent.Event{Kind: agent.EventTokenDelta, TextDelta: "The test passes now."},
				agent.Event{Kind: agent.EventTurnDone, TurnStats: &agent.TurnStats{OutputTokens: 412, InputTokens: 9800, Elapsed: 4 * time.Second}},
				agent.Event{Kind: agent.EventRunDone},
			)}},
		{ID: "t_limit", Area: "agent_loop", Label: "Stopped at the output token limit, at a full context window, by a refusal, by a content filter, or for a reason gohome does not know: notice", Anchor: "internal/llm/common.StopNotice",
			Covers: []string{"agent-event:notice"},
			Screen: &fcScreen{Marker: "Response cut off", Build: fcEvents(agent.Event{Kind: agent.EventNotice, Notice: common.StopNotice("max_tokens")})}},
		{ID: "t_empty", Area: "agent_loop", Label: "No tool call, and no text or only white space: a notice says so, unless the stop reason has its own. With no content at all, not even thinking, '[Empty reply]' is saved, so the next message is not joined to the unanswered one. The wire adapters send blank text and thinking-only replies as '[Empty reply]' too", Anchor: "internal/llm/common.EmptyReplyText",
			Screen: &fcScreen{Marker: "The model sent an empty reply.", Build: fcEvents(agent.Event{Kind: agent.EventNotice, Notice: "The model sent an empty reply."})}},
		{ID: "r_turn_err", Area: "agent_loop", Label: "Turn failed: add a '[Run failed]' reply so history stays valid", Anchor: "internal/agent.(*Agent).markRunFailed"},
		{ID: "r_cancelled", Area: "agent_loop", Label: "Cancelled (Esc Esc, Ctrl+C, /cancel): TUI shows Cancelled. and denies open prompts; agent emits turn_done cancelled", Anchor: "internal/agent.(*Agent).request",
			Screen: &fcScreen{Marker: "Cancelled.", Build: fcEvents(
				agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Let me check"},
				fcRunes("/cancel"), fcKeyEnter,
			)}},
		{ID: "r_cancel_mark", Area: "agent_loop", Label: "Last message not a reply: add one with the text streamed so far and '[Cancelled by the user]', so the next message is not joined to the cancelled one", Anchor: "internal/agent.(*Agent).markCancelled"},
		{ID: "r_cancel_cut", Area: "agent_loop", Label: "TUI cancel, no tool, compaction or steer in this run: remove the user message from history and session file, write a model switch made during the run again, emit rewound; TUI removes it from the chat and puts it back in the editor", Anchor: "internal/agent.(*Agent).cutRun",
			Covers: []string{"agent-event:rewound"},
			Screen: &fcScreen{Marker: "Your message is back in the editor", Build: fcEvents(
				agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Let me check"},
				fcRunes("/cancel"), fcKeyEnter,
				agent.Event{Kind: agent.EventRewound, RewoundText: "fix the failing test"},
			)}},
		{ID: "r_estimate", Area: "agent_loop", Label: "Before each request: estimate its size (last reported usage with input counts + an estimate of what is new; the whole history is estimated after a compaction or resume, or when no reply had input counts yet; 2.5 bytes per token for tool results, 4 for other text, and each image counts width * height / 750)", Anchor: "internal/agent.(*Agent).estimateTokens"},
		{ID: "r_compact_q", Area: "agent_loop", Label: "Estimate over the threshold (percentage or leftover)?", Anchor: "internal/agent.(CompactConfig).shouldCompact"},
		{ID: "r_compact", Area: "agent_loop", Label: "Compact (spinner: Compacting · <elapsed>): summarize older messages, keep the first 2 and last 4; the request is retried like a reply, with retry notices (spinner: Retrying compaction (n/max) in <time>, then Compacting (retry n/max)); an accepted summary with an unknown stop reason also shows a notice", Anchor: "internal/agent.(*Agent).compact",
			Covers: []string{"agent-event:compacting", "agent-event:compacted"},
			Screen: &fcScreen{Marker: "Context compacted: 120.0k -> 30.0k tokens", Build: fcEvents(agent.Event{Kind: agent.EventCompacted, CompactBefore: 120000, CompactAfter: 30000})}},
		{ID: "r_compact_reattach", Area: "agent_loop", Label: "skills.reattachOnCompact on? add the skills loaded in the summarized part to the summary (5,000 tokens each, 25,000 in total; skipped when still in the kept messages)", Anchor: "internal/agent.reattachBlocks"},
		{ID: "r_compact_skip", Area: "agent_loop", Label: "Too few messages, summary rejected (only white space, cut off, or not shorter), or still waiting for new messages or a model switch after a rejected summary or a request that failed with an error that is not retryable: skipped (notice on reject; /compact also says 'Nothing to compact')", Anchor: "internal/agent.(*Agent).compact"},
		{ID: "r_compact_fail", Area: "agent_loop", Label: "Compaction failed: notice, keep the full history; after an error that is not retryable, automatic compaction waits for new messages or a model switch", Anchor: "internal/agent.(*Agent).compactIfLarge",
			Screen: &fcScreen{Marker: "Keeping the full history", Build: fcEvents(agent.Event{Kind: agent.EventNotice, Notice: "Compaction failed: stream ended early. Keeping the full history."})}},
		{ID: "r_tools_q", Area: "agent_loop", Label: "Tool calls in the reply?", Anchor: "internal/agent.(*Agent).run"},
		{ID: "r_steer_q", Area: "agent_loop", Label: "Steer message waiting? add it and loop", Anchor: "internal/agent.(*Agent).drainSteer"},
		{ID: "r_steer_add", Area: "agent_loop", Label: "Message added to history, image paths in it attached; the TUI moves it from Pending into the chat at this point", Anchor: "internal/agent.(*Agent).deliverSteer",
			Covers: []string{"agent-event:steer_delivered"},
			Screen: &fcScreen{Marker: "also run go vet", Build: fcEvents(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "The test now passes."},
				agent.Event{Kind: agent.EventTurnDone, StopReason: "end_turn"},
				agent.Event{Kind: agent.EventSteerDelivered, SteerText: "also run go vet"})}},
		{ID: "r_done", Area: "agent_loop", Label: "Run done: session idle; queued messages are sent as one message. With an unread steer message they all go back to the editor instead, in the order they were written", Anchor: "internal/agent.(*Agent).run", Covers: []string{"agent-event:run_done"}},

		{ID: "d_each", Area: "tool_dispatch", Label: "For each tool call, in order", Anchor: "internal/agent.(*Agent).run"},
		{ID: "d_cancelled", Area: "tool_dispatch", Label: "Run cancelled: result 'skipped: cancelled'; a steer is left for the next run", Anchor: "internal/agent.cancelSkipMsg"},
		{ID: "d_deny_skipped", Area: "tool_dispatch", Label: "An earlier call of this message got a plain deny: skipped without an approval prompt", Anchor: "internal/agent.denySkipMsg"},
		{ID: "d_steered", Area: "tool_dispatch", Label: "Steer arrived before this call: skipped, model told to call again if needed", Anchor: "internal/agent.steerSkipMsg"},
		{ID: "d_invalid", Area: "tool_dispatch", Label: "Invalid input JSON: model asked to retry", Anchor: "internal/agent.invalidToolInputMsg"},
		{ID: "d_wrong_key", Area: "tool_dispatch", Label: "Input key that is a property of the tool only when case is ignored, or a property given twice: not run and no prompt, because a prompt could show another value than the one that runs. The model is told the right key", Anchor: "internal/tools.(*Registry).CheckKeys"},
		{ID: "d_guard", Area: "tool_dispatch", Label: "Guard check; approval saved to the session, but not for a question, because its result clears the park. When the parked call of a resumed session is allowed, wait until the approval is on disk; other calls do not wait", Anchor: "internal/agent.(*Agent).dispatchTool"},
		{ID: "d_unsaved", Area: "tool_dispatch", Label: "The approval of the parked call cannot be saved: the call does not run and stays parked, and the run ends with an error (in a subagent, the parent stays parked too). A cancel at the same time wins", Anchor: "internal/agent.ErrApprovalNotSaved"},
		{ID: "d_guard_err", Area: "tool_dispatch", Label: "Guard error: error result", Anchor: "internal/agent.(*Agent).dispatchTool"},
		{ID: "d_park", Area: "tool_dispatch", Label: "Nobody can answer the approval now: save a parked event for this call and end the run. This call and the later ones get no result, so a later process can carry on from here. A cancel at the same time wins: 'skipped: cancelled'", Anchor: "internal/agent.(*Agent).park"},
		{ID: "d_refused", Area: "tool_dispatch", Label: "Refused: emit tool_refused (TUI ignores it, headless counts it); refusal text is the result, run continues", Anchor: "internal/agent.(*Agent).dispatchTool",
			Covers: []string{"agent-event:tool_refused"},
			Screen: &fcScreen{Marker: "denied by the built-in denylist", Height: 30, Build: fcEvents(refusedCall,
				agent.Event{Kind: agent.EventToolRefused, ToolCallID: "t1", ToolName: "shell", ErrMessage: refusedText},
				agent.Event{Kind: agent.EventToolResult, ToolCallID: "t1", Result: &agent.ToolResult{ToolUseID: "t1", Content: refusedText, IsError: true}},
				fcSelectLastExpanded{},
			)}},
		{ID: "d_deny_info", Area: "tool_dispatch", Label: "Deny and continue: result tells the model to try another way, run continues", Anchor: "internal/agent.(*Agent).dispatchTool"},
		{ID: "d_deny_steer", Area: "tool_dispatch", Label: "Deny with message: the result says that the user denied the call, then the message; run continues (the prompt and control mode do not take an empty message)", Anchor: "internal/agent.steerDeniedPrefix"},
		{ID: "d_denied", Area: "tool_dispatch", Label: "Plain deny: result 'denied by user'; later calls of this message are skipped and the run ends after it", Anchor: "internal/agent.(*Agent).dispatchTool",
			Covers: []string{"agent-event:tool_denied"},
			Screen: &fcScreen{Marker: "Tool call denied. Waiting for your input.", Build: fcEvents(call, result("Tool call denied by user.", true), agent.Event{Kind: agent.EventToolDenied})}},
		{ID: "d_unknown", Area: "tool_dispatch", Label: "Unknown tool: error result, without an approval prompt", Anchor: "internal/tools.(*Registry).Get"},
		{ID: "d_exec", Area: "tool_dispatch", Label: "Emit tool_started (spinner: Running <tool>: <arg> · <elapsed>), then execute the tool (sudo password passed in the context)", Anchor: "internal/agent.safeExecute", Covers: []string{"agent-event:tool_started"},
			Screen: &fcScreen{Marker: "Running shell: go test ./parser/ · 0.0s", Build: fcEvents(agent.Event{Kind: agent.EventSending}, call,
				agent.Event{Kind: agent.EventToolStarted, ToolCallID: "t1", ToolName: "shell", InputJSON: fcShellIn})}},
		{ID: "d_question_stop", Area: "tool_dispatch", Label: "User dismissed the question (tools.ErrStopRun): handled as a plain deny, the run ends after this message; in a subagent only the child stops", Anchor: "internal/agent.(*Agent).dispatchTool"},
		{ID: "d_panic", Area: "tool_dispatch", Label: "Tool panicked, or returned an error without an error result: the error is the result, loop keeps going", Anchor: "internal/agent.safeExecute"},
		{ID: "d_cut", Area: "tool_dispatch", Label: "Result larger than what is left of 25% of the context window for the results of this reply: cut to that size, or to 1,000 bytes, with a note on how to get the rest. shell and subagent keep the start and the end. Text of the user (question, deny message) is not cut", Anchor: "internal/agent.capResult"},
		{ID: "d_result", Area: "tool_dispatch", Label: "Record the result and its images: save it, emit tool_result", Anchor: "internal/agent.(*Agent).recordToolResult",
			Covers: []string{"agent-event:tool_result", "block:tool_result"},
			Screen: &fcScreen{Marker: "got 1 token, want 0", Build: fcEvents(call, result(fcShellOut, false))}},
		{ID: "d_result_err", Area: "tool_dispatch", Label: "Tool returned an error result", Anchor: "internal/agent.(*Agent).recordToolResult",
			Screen: &fcScreen{Marker: "old_string not found", Build: fcEvents(
				agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "edit", InputJSON: `{"path":"parser/parser.go","old_string":"x","new_string":"y"}`},
				result("edit: old_string not found in parser/parser.go", true),
			)}},
		{ID: "d_after", Area: "tool_dispatch", Label: "All results sent as one message; final steer check, but not after a plain deny: an unread message goes back to the user", Anchor: "internal/agent.(*Agent).run"},
	}
	edges := []fcEdge{
		{"r_attach", "r_start", ""},
		{"r_start", "r_estimate", ""},
		{"r_start", "r_dir_reset", "folder outside"},
		{"st_loop", "r_resume", "resume a parked call"},
		{"st_loop", "r_refuse_parked", "a call still waits"},
		{"r_refuse_parked", "r_done", ""},
		{"r_resume", "d_each", "from the parked call"},
		{"r_estimate", "r_compact_q", ""},
		{"r_sending", "t_client", ""},
		{"t_client", "r_turn_err", "none"},
		{"t_client", "t_stream", "ok"},
		{"t_client", "t_images_off", "images turned off"},
		{"t_images_off", "t_stream", ""},
		{"t_retry", "t_image_rejected", "other 4xx, request has images"},
		{"t_image_rejected", "t_stream", "send again once"},
		{"t_stream", "t_retry", "failed attempt"},
		{"t_stream", "t_header_timeout", "no headers in time"},
		{"t_header_timeout", "r_turn_err", ""},
		{"t_stream", "t_server_timeout", "408, 504 or 524"},
		{"t_events", "t_server_timeout", "timeout error in the stream"},
		{"t_server_timeout", "r_turn_err", ""},
		{"t_retry", "t_retry_notice", "retries left"},
		{"t_retry_notice", "t_stream", "after the wait"},
		{"t_retry", "r_turn_err", "no retries left"},
		{"t_stream", "t_events", "response"},
		{"t_events", "t_text", "text_delta"},
		{"t_events", "t_think", "thinking_delta"},
		{"t_events", "t_think_done", "thinking_done"},
		{"t_events", "t_redacted", "redacted_thinking"},
		{"t_events", "t_toolcall", "tool_call_done"},
		{"t_events", "t_early_retry", "overloaded or transient error"},
		{"t_early_retry", "t_retry_notice", "nothing shown, retries left"},
		{"t_early_retry", "t_error", "content shown or no retries left"},
		{"t_events", "t_idle", "idle timeout"},
		{"t_idle", "t_error", ""},
		{"t_events", "t_error", "error"},
		{"t_events", "t_cut", "closed early"},
		{"t_events", "t_half", "end marker, reply not complete"},
		{"t_half", "t_error", ""},
		{"t_events", "t_not_stream", "not an event stream"},
		{"t_not_stream", "t_error", ""},
		{"t_events", "r_cancelled", "cancelled"},
		{"t_events", "t_done", "turn_done"},
		{"t_error", "r_turn_err", ""},
		{"t_cut", "t_early_retry", ""},
		{"t_done", "t_limit", "stop reason is not a normal end"},
		{"t_done", "t_empty", "no text or tool call"},
		{"t_empty", "r_tools_q", ""},
		{"t_done", "r_tools_q", ""},
		{"r_turn_err", "r_done", ""},
		{"r_cancelled", "r_cancel_cut", "TUI cancel, nothing run"},
		{"r_cancel_cut", "r_done", ""},
		{"r_cancelled", "r_cancel_mark", "no reply yet, something ran"},
		{"r_cancelled", "r_done", "reply done"},
		{"r_cancel_mark", "r_done", ""},
		{"r_compact_q", "r_compact", "yes"},
		{"r_compact", "r_compact_reattach", "summary accepted"},
		{"r_compact", "r_compact_skip", "not possible"},
		{"r_compact", "r_compact_fail", "error"},
		{"r_compact_q", "r_sending", "no"},
		{"r_compact", "r_sending", ""},
		{"r_tools_q", "d_each", "yes"},
		{"r_tools_q", "r_steer_q", "no"},
		{"r_steer_q", "r_steer_add", "yes"},
		{"r_steer_add", "r_estimate", ""},
		{"r_steer_q", "r_done", "no"},

		{"d_each", "d_cancelled", "cancelled"},
		{"d_each", "d_deny_skipped", "earlier plain deny"},
		{"d_each", "d_steered", "steer waiting"},
		{"d_each", "d_invalid", "invalid input"},
		{"d_each", "d_wrong_key", "wrong or repeated key"},
		{"d_each", "d_unknown", "not registered"},
		{"d_each", "d_guard", ""},
		{"d_guard", "g_check", ""},
		{"d_guard", "d_park", "parked"},
		{"d_guard", "d_unsaved", "approval not saved"},
		{"d_unsaved", "r_done", ""},
		{"d_park", "r_done", ""},
		{"g_classify_cancel", "d_guard_err", ""},
		{"g_denylisted", "d_refused", ""},
		{"g_refuse", "d_refused", ""},
		{"g_denied_continue", "d_deny_info", ""},
		{"g_sudo_result", "d_deny_info", "deny and continue"},
		{"g_sudo_result", "d_deny_steer", "deny with message"},
		{"g_denied_steer", "d_deny_steer", ""},
		{"g_denied_steer", "d_denied", "empty message"},
		{"g_denied", "d_denied", ""},
		{"g_unknown", "d_denied", ""},
		{"g_yolo", "d_exec", "allow"},
		{"g_whitelist", "d_exec", "allow"},
		{"g_auto_skip", "d_exec", "allow"},
		{"g_auto_safe", "d_exec", "allow"},
		{"g_sudo_result", "d_exec", "password given"},
		{"g_once", "d_exec", "allow"},
		{"g_always", "d_exec", "allow"},
		{"g_always_once", "d_exec", "allow"},
		{"d_exec", "d_panic", "panic or error"},
		{"d_exec", "d_question_stop", "question dismissed"},
		{"d_question_stop", "d_result", ""},
		{"d_exec", "d_result", "ok"},
		{"d_exec", "d_cut", "over the limit for results"},
		{"d_cut", "d_result", ""},
		{"d_exec", "d_result_err", "error"},
		{"d_cancelled", "d_result", ""},
		{"d_deny_skipped", "d_result", ""},
		{"d_steered", "d_result", ""},
		{"d_invalid", "d_result", ""},
		{"d_wrong_key", "d_result", ""},
		{"d_guard_err", "d_result", ""},
		{"d_refused", "d_result", ""},
		{"d_deny_info", "d_result", ""},
		{"d_deny_steer", "d_result", ""},
		{"d_denied", "d_result", ""},
		{"d_unknown", "d_result", ""},
		{"d_panic", "d_result", ""},
		{"d_result_err", "d_result", ""},
		{"d_result", "d_each", "next call"},
		{"d_result", "d_after", "last call"},
		{"d_after", "r_done", "plain deny"},
		{"d_after", "r_estimate", "loop"},
		{"d_after", "r_steer_add", "steer waiting"},
	}
	return nodes, edges
}

type fcSelectLastExpanded struct{}

func fcEvents(evs ...any) func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "fix the failing test in parser_test.go"})
		for _, x := range evs {
			switch x := x.(type) {
			case agent.Event:
				x.SessionID = "main"
				switch x.Kind {
				case agent.EventSending, agent.EventCompacting, agent.EventThinkingDelta, agent.EventTokenDelta:
					m.StartRunForTest()
				}
				m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: x})
			case tea.KeyPressMsg:
				m = apply(m, x)
			case fcSelectLastExpanded:
				m = apply(m, fcKeyUp)
				m = apply(m, fcKeyEnter)
			}
		}
		return m
	}
}
