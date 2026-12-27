package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

const nothingRunningMsg = "Nothing is running. Use /quit to leave; resume later with gohome --resume."

var backgroundMenuItems = []struct {
	label, desc string
	policy      BackgroundPolicy
}{
	{"Park", "stop and wait for me to resume", BackgroundPark},
	{"Carry on, deny", "refuse it, the model tries another way", BackgroundDeny},
	{"Carry on, auto", "the classifier decides, else refuse", BackgroundAuto},
	{"Carry on, yolo", "allow everything", BackgroundYolo},
	{"Back to the session", "", ""},
}

type BackgroundMenu struct {
	selected int
	denyOff  bool
	maxH     int
	low      bool
	onPick   func(BackgroundPolicy) tea.Cmd
	onClose  func()
}

func NewBackgroundMenu(denyOff bool, onPick func(BackgroundPolicy) tea.Cmd, onClose func()) *BackgroundMenu {
	return &BackgroundMenu{denyOff: denyOff, onPick: onPick, onClose: onClose}
}

func (b *BackgroundMenu) SetMaxH(h int) { b.maxH = h }

func (b *BackgroundMenu) available(i int) bool {
	return !b.denyOff || backgroundMenuItems[i].policy != BackgroundDeny
}

func (b *BackgroundMenu) Render(width int) []string {
	choices := make([]choice, len(backgroundMenuItems))
	for i, it := range backgroundMenuItems {
		choices[i] = choice{it.label, it.desc, !b.available(i)}
	}
	p := panel{
		kind:  panelInfo,
		title: "Send this session to the background",
		sections: []panelSection{
			textSection(lipgloss.NewStyle(), width, "When a tool call needs your approval:"),
			choiceSection(choices, b.selected, width),
			textSection(tlTheme.Hint, width, "gohome keeps running here. The shell prompt does not come back."),
		},
		keys: []panelKey{{"↑↓ choose", 2}, {"Enter confirm", 1}, {"Esc back to the session", 0}},
		low:  &b.low,
	}
	return []string{p.render(width, b.maxH)}
}

func (b *BackgroundMenu) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if b.low && key != "esc" {
		return nil
	}
	switch key {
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

func (m *Model) closeBackgroundMenu() {
	if !m.backgroundMenuOpen() {
		return
	}
	m.activeModal = nil
	m.guardPrompts()
	m.lastInputAt = time.Time{}
	m.promotePrompt()
}

func (m *Model) pickBackground(p BackgroundPolicy) tea.Cmd {
	if !m.runActive() {
		m.closeBackgroundMenu()
		m.statusMsg = nothingRunningMsg
		return nil
	}
	unsent := m.takeUnsentInput()
	if err := m.slashCB.Background(p, append(unsent, m.queuedInputs()...)); err != nil {
		m.closeBackgroundMenu()
		m.addNotice(m.focused, fmt.Sprintf("/background: %v", err))
		if len(unsent) > 0 {
			return m.sendInputCmd(unsent[0])
		}
		return nil
	}
	m.activeModal = nil
	m.detached = true
	m.pendingMessages = nil
	return tea.Quit
}

func (m *Model) queuedInputs() []agent.UserInput {
	if len(m.pendingMessages) == 0 {
		return nil
	}
	return []agent.UserInput{{Text: m.joinQueued()}}
}

func (m *Model) takeUnsentInput() []agent.UserInput {
	if s := m.lastSend; s != nil && !s.in.Cancelled() && s.taken.CompareAndSwap(false, true) {
		return []agent.UserInput{s.in}
	}
	return nil
}

func (m *Model) UnreadSubagentMessage() string {
	for _, sv := range m.sessions {
		if sv.Depth > 0 && sv.PendingSteer != "" {
			return sanitizeText(sv.PendingSteer)
		}
	}
	return ""
}

func (m *Model) Handover() (queued []agent.UserInput, active bool) {
	if !m.runActive() {
		return nil, false
	}
	queued = append(m.takeUnsentInput(), m.queuedInputs()...)
	m.pendingMessages = nil
	return queued, true
}

func (m *Model) CachedSudoPassword() string {
	if !m.settings.CacheSudoPassword {
		return ""
	}
	return m.sudoPasswordCache
}
