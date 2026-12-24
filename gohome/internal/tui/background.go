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

// BackgroundPolicy says what happens to a tool call that needs approval in a
// background run. A question parks under BackgroundPark, and gets no answer
// under the others.
type BackgroundPolicy string

const (
	// BackgroundPark ends the run at the call, which then waits for the user.
	BackgroundPark BackgroundPolicy = "park"
	// The others decide as the headless policy of the same name does.
	BackgroundDeny BackgroundPolicy = "deny"
	BackgroundAuto BackgroundPolicy = "auto"
	BackgroundYolo BackgroundPolicy = "yolo"
)

// ErrBackgroundDone is returned by AwaitUserInput when a background run has
// no more input.
var ErrBackgroundDone = errors.New("background run done")

// background is the state of a detached Frontend.
type background struct {
	policy       BackgroundPolicy
	sudoPassword string
	sudoCall     string // ID of the last call that got sudoPassword
	queued       []agent.UserInput
	parked       bool // a call was parked; a cancel can still end the run instead
}

// Detach puts the frontend in background mode: no screen. Nothing more is
// sent to the program, p decides approvals and questions, an open prompt
// included, and AwaitUserInput returns a steer the run did not read, the inputs in queued in
// order, then ErrBackgroundDone. sudoPassword is the password the user already
// gave, or "". Only the first call counts.
//
// Detach does not wait for the program, so it can be called from Update.
func (f *Frontend) Detach(p BackgroundPolicy, queued []agent.UserInput, sudoPassword string) {
	// Not sendMu: a sender can hold it until Update returns.
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isDetached() {
		return
	}
	f.bg = background{policy: p, sudoPassword: sudoPassword, queued: slices.Clone(queued)}
	f.pending = nil
	close(f.detached)
}

// Background returns the background policy, and whether the frontend is in
// background mode.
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

// decideBackground answers an approval request in background mode. A call
// that only needs a password the process already has is allowed with it under
// every policy.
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

// dropRejectedPassword forgets the sudo password when ev is the result of the
// call that got it last and sudo rejected it, as the TUI does.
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

// decideQuestion settles a question in background mode: park waits for the user
// (tools.ErrParked). Under the other policies the run goes on without an
// answer, and the model uses its own judgement.
func (f *Frontend) decideQuestion() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bg.policy != BackgroundPark {
		return nil
	}
	f.bg.parked = true
	return tools.ErrParked
}

// nextBackgroundInput is AwaitUserInput in background mode. It never blocks.
// A stopped or parked run gets no more messages.
func (f *Frontend) nextBackgroundInput(ctx context.Context) (agent.UserInput, error) {
	if err := ctx.Err(); err != nil {
		return agent.UserInput{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bg.parked {
		return agent.UserInput{}, ErrBackgroundDone
	}
	// A message the TUI was handing over when it detached was sent before
	// the queued ones.
	select {
	case in := <-f.input:
		return in, nil
	default:
	}
	// The run ended before it read the steer. Nobody can put it back into the
	// editor now. It was typed before the queued messages.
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
