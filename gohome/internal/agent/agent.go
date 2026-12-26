// Package agent runs the model loop.
package agent

import (
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type Agent struct {
	Tools      *tools.Registry
	Guard      *guard.Guard
	Frontend   Frontend
	State      *SessionState
	Prompt     sysprompt.Prompt
	CompactCfg CompactConfig

	compactWait compactWait
	sizeMark    sizeMark
	mark        runMark
	lastReply   string

	Home string

	Skills *skills.Set

	AllowCdOutsideProject bool
}
