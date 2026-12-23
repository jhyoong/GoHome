package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// nothingRunningMsg is the status shown when Ctrl+Z or /background finds no
// run to send to the background.
const nothingRunningMsg = "Nothing is running. Use /quit to leave; resume later with gohome --resume."

// backgroundMenuItems are the menu rows, in order. Key n picks row n; the
// last row closes the menu.
var backgroundMenuItems = []struct {
	label  string
	policy BackgroundPolicy
}{
	{"Park: stop and wait for me to resume", BackgroundPark},
	{"Carry on, deny: refuse it, the model tries another way", BackgroundDeny},
	{"Carry on, auto: the classifier decides, else refuse", BackgroundAuto},
	{"Carry on, yolo: allow everything", BackgroundYolo},
	{"Back to the session", ""},
}

// backgroundMenuDenyRow is the index of the deny row, which is unavailable
// while yolo or auto is on.
const backgroundMenuDenyRow = 1

var backgroundMenuDimStyle = lipgloss.NewStyle().Faint(true)

// BackgroundMenu is the modal where the user picks what happens to approvals
// when the session goes to the background.
type BackgroundMenu struct {
	selected int
	denyOff  bool
	onPick   func(BackgroundPolicy) tea.Cmd
	onClose  func()
}

// NewBackgroundMenu returns the menu. denyOff greys out the deny row. onPick
// is called with the chosen policy; onClose when the user goes back.
func NewBackgroundMenu(denyOff bool, onPick func(BackgroundPolicy) tea.Cmd, onClose func()) *BackgroundMenu {
	return &BackgroundMenu{denyOff: denyOff, onPick: onPick, onClose: onClose}
}

func (b *BackgroundMenu) available(i int) bool {
	return !b.denyOff || i != backgroundMenuDenyRow
}

// Render implements Component.
func (b *BackgroundMenu) Render(width int) []string {
	var sb strings.Builder
	sb.WriteString("Send this session to the background\n")
	sb.WriteString("When a tool call needs your approval:\n")
	for i, it := range backgroundMenuItems {
		marker := "  "
		if i == b.selected {
			marker = "> "
		}
		line := fmt.Sprintf("%s[%d] %s", marker, i+1, it.label)
		if !b.available(i) {
			line = backgroundMenuDimStyle.Render(line)
		}
		sb.WriteString(line + "\n")
	}
	sb.WriteString("Esc: back to the session | arrows to navigate\n")
	sb.WriteString("gohome keeps running here. The shell prompt does not come back.")
	boxW := approvalBoxWidth(width)
	return []string{approvalBoxStyle.Width(boxW + approvalBoxStyle.GetHorizontalBorderSize()).Render(sb.String())}
}

// HandleInput implements Interactive.
func (b *BackgroundMenu) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch key := msg.String(); key {
	case "up":
		b.move(-1)
	case "down":
		b.move(1)
	case "enter":
		return b.choose(b.selected)
	case "esc":
		b.onClose()
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '0'+byte(len(backgroundMenuItems)) {
			return b.choose(int(key[0] - '1'))
		}
	}
	return nil
}

// move selects the next available row in direction d, wrapping around.
func (b *BackgroundMenu) move(d int) {
	n := len(backgroundMenuItems)
	for i := 1; i <= n; i++ {
		j := ((b.selected+d*i)%n + n) % n
		if b.available(j) {
			b.selected = j
			return
		}
	}
}

func (b *BackgroundMenu) choose(i int) tea.Cmd {
	if !b.available(i) {
		return nil
	}
	if p := backgroundMenuItems[i].policy; p != "" {
		return b.onPick(p)
	}
	b.onClose()
	return nil
}

// openBackgroundMenu is Ctrl+Z and /background. The menu opens only over the
// plain session view with a run going. While it is open, approval requests are
// held back (handleApprovalReq): its keys would allow a call in the prompt.
func (m *Model) openBackgroundMenu() {
	if m.slashCB.Background == nil {
		m.statusMsg = "/background: not configured"
		return
	}
	if m.promptOpen() || m.activeModal != nil {
		return
	}
	if !m.runActive() {
		m.statusMsg = nothingRunningMsg
		return
	}
	m.statusMsg = ""
	m.activeModal = NewBackgroundMenu(m.yolo || m.auto, m.pickBackground, m.closeBackgroundMenu)
}

func (m *Model) backgroundMenuOpen() bool {
	_, ok := m.activeModal.(*BackgroundMenu)
	return ok
}

// closeBackgroundMenu goes back to the session and shows the approval prompt
// that was held back, if any. A key for the menu can be repeated, so for a
// moment no prompt takes input, also not one that arrives after this.
func (m *Model) closeBackgroundMenu() {
	if !m.backgroundMenuOpen() {
		return
	}
	m.activeModal = nil
	m.promptsDeafUntil = m.now().Add(promptGuardDelay)
	m.promotePrompt()
}

// pickBackground calls the Background callback with policy p. On success the
// TUI quits and the process goes on without a screen. The run is not
// cancelled and no approval is answered: the frontend applies the policy to
// the requests that were held back while the menu was open.
func (m *Model) pickBackground(p BackgroundPolicy) tea.Cmd {
	if !m.runActive() {
		m.closeBackgroundMenu()
		m.statusMsg = nothingRunningMsg
		return nil
	}
	msg, err := m.slashCB.Background(p, m.queuedInputs())
	if err != nil {
		m.closeBackgroundMenu()
		m.addNotice(m.focused, fmt.Sprintf("/background: %v", err))
		return nil
	}
	m.activeModal = nil
	m.detached = true
	m.detachMsg = msg
	// The queue now belongs to the background run. A run-end event on its
	// way would send it a second time.
	m.pendingMessages = nil
	return tea.Quit
}

// queuedInputs returns the queued messages as one input, or nothing when there
// are none.
func (m *Model) queuedInputs() []agent.UserInput {
	if len(m.pendingMessages) == 0 {
		return nil
	}
	return []agent.UserInput{{Text: m.joinQueued()}}
}

// Handover is for a terminal that went away: it reports whether a run is
// active, and takes the inputs the agent has not got yet, in order. Call it
// after the program has ended. The first input can be one that was submitted so
// late that its command did not run any more.
func (m *Model) Handover() (queued []agent.UserInput, active bool) {
	if !m.runActive() {
		return nil, false
	}
	if s := m.lastSend; s != nil && s.taken.CompareAndSwap(false, true) {
		queued = append(queued, s.in)
	}
	queued = append(queued, m.queuedInputs()...)
	m.pendingMessages = nil
	return queued, true
}

// CachedSudoPassword returns the sudo password the user already gave, or ""
// when there is none or caching is off.
func (m *Model) CachedSudoPassword() string {
	if !m.settings.CacheSudoPassword {
		return ""
	}
	return m.sudoPasswordCache
}

// DetachMessage returns the text to print after the TUI exits, set when the
// session went to the background.
func (m *Model) DetachMessage() string { return m.detachMsg }
