package agent

import (
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Agent drives a single agentic session: it owns the tools, guardrail,
// frontend, and session state, and orchestrates the turn loop.
type Agent struct {
	Tools    *tools.Registry
	Guard    *guard.Guard
	Frontend Frontend
	State    *SessionState
	// Prompt is the system prompt, kept as sections so a subagent can
	// replace only the identity (see sysprompt.Prompt).
	Prompt     sysprompt.Prompt
	CompactCfg CompactConfig

	// compactWait holds back compaction after a rejected summary.
	compactWait compactWait
	// sizeMark is the last measured request size, for the pre-turn check.
	sizeMark sizeMark
	// mark is where the current run's user message starts, for cutRun.
	mark runMark

	// Home is the gohome home directory used to compute subagent JSONL paths.
	Home string

	// Skills holds the skills found at startup, for /<skill-name> in a user
	// message. Nil means skills are off.
	Skills *skills.Set
}
