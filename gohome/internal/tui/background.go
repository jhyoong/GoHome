package tui

import (
	"context"
	"errors"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type BackgroundPolicy string

const (
	BackgroundPark BackgroundPolicy = "park"
	BackgroundDeny BackgroundPolicy = "deny"
	BackgroundAuto BackgroundPolicy = "auto"
	BackgroundYolo BackgroundPolicy = "yolo"
)

var ErrBackgroundDone = errors.New("background run done")

type background struct {
	policy       BackgroundPolicy
	sudoPassword string
	sudoCall     string
	queued       []agent.UserInput
	parked       bool
}

func (f *Frontend) Detach(p BackgroundPolicy, queued []agent.UserInput, sudoPassword string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isDetached() {
		return
	}
	f.bg = background{policy: p, sudoPassword: sudoPassword, queued: slices.Clone(queued)}
	f.pending = nil
	close(f.detached)
}

func (f *Frontend) Background() (BackgroundPolicy, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bg.policy, f.isDetached()
}

func (f *Frontend) isDetached() bool {
	select {
	case <-f.detached:
		return true
	default:
		return false
	}
}

func (f *Frontend) decideBackground(req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pw := f.bg.sudoPassword
	if pw != "" && req.NeedsSudoPassword {
		f.bg.sudoCall = req.ToolUseID
	}
	if f.bg.policy != BackgroundPark {
		return headless.Decide(headless.Policy(f.bg.policy), req, pw), nil
	}
	if req.PasswordOnly && pw != "" {
		return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: pw}, nil
	}
	f.bg.parked = true
	return guard.ApprovalDecision{}, tools.ErrParked
}

func (f *Frontend) dropRejectedPassword(ev agent.Event) {
	if ev.Kind != agent.EventToolResult || ev.Result == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if id := f.bg.sudoCall; id != "" && id == ev.Result.ToolUseID && sudoRejected(ev.Result.Content) {
		f.bg.sudoPassword = ""
	}
}

func (f *Frontend) decideQuestion() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bg.policy != BackgroundPark {
		return nil
	}
	f.bg.parked = true
	return tools.ErrParked
}

func (f *Frontend) nextBackgroundInput(ctx context.Context) (agent.UserInput, error) {
	if err := ctx.Err(); err != nil {
		return agent.UserInput{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bg.parked {
		return agent.UserInput{}, ErrBackgroundDone
	}
	select {
	case in := <-f.input:
		return in, nil
	default:
	}
	if text := drainSteer(f.steer); text != "" {
		return agent.UserInput{Text: text}, nil
	}
	if len(f.bg.queued) == 0 {
		return agent.UserInput{}, ErrBackgroundDone
	}
	in := f.bg.queued[0]
	f.bg.queued = f.bg.queued[1:]
	return in, nil
}
