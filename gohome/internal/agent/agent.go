package agent

import (
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Agent drives a single agentic session: it owns the tools, guardrail,
// frontend, and session state, and orchestrates the turn loop.
type Agent struct {
	Tools    *tools.Registry
	Guard    *guard.Guard
	Frontend Frontend
	State    *SessionState
	System   string
	// Env is appended to System on every turn (see EnvBlock). It is kept
	// apart so it also applies to a custom or model-supplied system prompt.
	Env           string
	CompactCfg    CompactConfig
	CompactPrompt string

	// compactWait holds back compaction after a rejected summary.
	compactWait compactWait
	// sizeMark is the last measured request size, for the pre-turn check.
	sizeMark sizeMark

	// Home is the gohome home directory used to compute subagent JSONL paths.
	Home string
}
