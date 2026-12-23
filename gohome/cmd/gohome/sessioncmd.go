package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

// The session commands print what another program asks about saved sessions, or
// act on one, and exit. They read no settings and use no model, so they work
// when gohome itself cannot start.

// sessionFlags are the flags of the session commands. Each one takes no other
// flag than --cwd.
var sessionFlags = []string{"list-sessions", "show-session", "stop-session", "delete-session"}

// sessionCommand returns the session command among the flags set, or "" when
// there is none.
func sessionCommand(set []string) (string, error) {
	i := slices.IndexFunc(set, func(name string) bool { return slices.Contains(sessionFlags, name) })
	if i < 0 {
		return "", nil
	}
	for _, name := range set {
		if name != set[i] && name != "cwd" {
			return "", fmt.Errorf("--%s cannot be used with --%s", name, set[i])
		}
	}
	return set[i], nil
}

// runSessionCommand runs the session command name and returns the exit code. id
// is the value of its flag. All but list-sessions look in the folder cwd.
func runSessionCommand(name, id, home, cwd string, stdout, stderr io.Writer) int {
	var err error
	switch name {
	case "list-sessions":
		err = listSessions(home, stdout)
	case "show-session":
		err = showSession(home, cwd, id, stdout)
	case "stop-session":
		err = stopSession(home, cwd, id, stderr)
	case "delete-session":
		err = deleteSession(home, cwd, id)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gohome: %v\n", err)
		return exitError
	}
	return exitOK
}

// listedSession is one line of --list-sessions.
type listedSession struct {
	ID         string           `json:"id"`
	CWD        string           `json:"cwd"`
	Title      string           `json:"title"`
	StartedAt  time.Time        `json:"startedAt"`
	LastActive time.Time        `json:"lastActive"`
	Parked     bool             `json:"parked"`
	Live       bool             `json:"live"`
	LockMode   session.LockMode `json:"lockMode,omitempty"`
}

func listSessions(home string, stdout io.Writer) error {
	listings, err := session.ListAll(home)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(stdout)
	for _, l := range listings {
		if err := enc.Encode(listedSession{
			ID: l.ID, CWD: l.CWD, Title: l.Title, StartedAt: l.StartedAt, LastActive: l.LastActive,
			Parked: l.Parked, Live: l.Live, LockMode: l.LockMode,
		}); err != nil {
			return err
		}
	}
	return nil
}

// shownSession is the object of --show-session.
type shownSession struct {
	ID        string           `json:"id"`
	CWD       string           `json:"cwd"`
	Model     string           `json:"model"` // the name --model takes
	State     string           `json:"state"`
	Live      bool             `json:"live"`
	LockMode  session.LockMode `json:"lockMode,omitempty"`
	Usage     common.Usage     `json:"usage"`
	Messages  []common.Message `json:"messages"`
	Subagents []shownSubagent  `json:"subagents"`
}

type shownSubagent struct {
	ID               string           `json:"id"`
	ParentToolUseIDs []string         `json:"parentToolUseIDs"`
	Messages         []common.Message `json:"messages"`
}

// stateOpen is the state of a session that another gohome has in the
// foreground. The other states are those of the viewer.
const stateOpen = "open"

func showSession(home, cwd, id string, stdout io.Writer) error {
	path, err := findSession(home, cwd, id)
	if err != nil {
		return err
	}
	// The lock comes first, as in runWatch.status.
	info, live, err := session.ReadLock(path)
	if err != nil {
		return fmt.Errorf("session lock: %w", err)
	}
	w := newRunWatch(home, cwd, path)
	st, err := w.load(info, live)
	if err != nil {
		return err
	}

	out := shownSession{
		ID:        w.id,
		CWD:       cwd,
		Model:     w.modelConfig,
		State:     string(st.State),
		Live:      live,
		Usage:     st.Usage,
		Messages:  shownMessages(st.History),
		Subagents: []shownSubagent{},
	}
	if live {
		out.LockMode = info.Mode
		if info.Mode != session.LockBackground {
			out.State = stateOpen
		}
	}
	for _, child := range st.Children {
		out.Subagents = append(out.Subagents, shownSubagent{
			ID:               child.ID,
			ParentToolUseIDs: append([]string{}, child.ParentToolUseIDs...),
			Messages:         shownMessages(child.History),
		})
	}
	return json.NewEncoder(stdout).Encode(out)
}

// blockSkill stands for the text of a skill, which is not for the reader. Its
// Text is the name of the skill.
const blockSkill common.BlockKind = "skill"

// shownMessages copies msgs without what only the model reads. It never returns
// nil.
func shownMessages(msgs []common.Message) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for _, msg := range msgs {
		blocks := make([]common.Block, 0, len(msg.Content))
		for _, b := range msg.Content {
			switch b.Kind {
			case common.BlockRedactedThinking:
				continue
			case common.BlockThinking:
				b.Signature = ""
			case common.BlockText:
				if msg.Role != common.RoleUser {
					break
				}
				if name, _, ok := skills.ParseBlock(b.Text); ok {
					b = common.Block{Kind: blockSkill, Text: name}
				}
			}
			blocks = append(blocks, b)
		}
		msg.Content = blocks
		out = append(out, msg)
	}
	return out
}

// stopSession asks a run in the background to stop. It does not wait for its
// end.
func stopSession(home, cwd, id string, stderr io.Writer) error {
	path, err := findSession(home, cwd, id)
	if err != nil {
		return err
	}
	// runWatch.stop says nothing when there is no run, so look first.
	_, live, err := session.ReadLock(path)
	if err != nil {
		return fmt.Errorf("session lock: %w", err)
	}
	if !live {
		_, _ = fmt.Fprintf(stderr, "gohome: session %s is not running\n", session.IDOf(path))
		return nil
	}
	return newRunWatch(home, cwd, path).stop()
}

// deleteSession deletes a session as /resume does.
func deleteSession(home, cwd, id string) error {
	path, err := findSession(home, cwd, id)
	if err != nil {
		return err
	}
	err = session.Remove(path)
	if errors.Is(err, session.ErrLocked) {
		info, _, _ := session.ReadLock(path)
		return inUseError(path, info)
	}
	return err
}

// findSession returns the file of the saved session id of cwd. Unlike
// findSaved, an empty id is not the newest session.
func findSession(home, cwd, id string) (string, error) {
	path, err := session.Find(home, cwd, id)
	if err == nil && path == "" {
		err = noSessionError(id)
	}
	return path, err
}
