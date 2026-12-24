package tui

import (
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// ActiveModel is the active model after a reload rebuilt its client.
type ActiveModel struct {
	ConfigName, ModelName string
	ContextWindow         int
}

// Reloaded is the result of SlashCallbacks.ReloadSettings.
type Reloaded struct {
	Settings config.Settings // with defaults
	Restart  []string        // the settings changed since startup that apply after a restart
	Model    *ActiveModel    // set when the active model's client was rebuilt
	Notice   string          // for example, the active model was removed
	Changed  bool            // the settings differ from the last load
}

// SlashCallbacks holds optional callbacks for slash commands that require
// external coordination (session management, model switching, etc.).
// ResumeSession loads the chosen listing and returns the loaded session, whose
// ID may differ from the listing's, and its children.
type SlashCallbacks struct {
	NewSession    func() (string, error)
	ResumeSession func(l session.Listing) (*session.Session, []*session.Session, error)
	CancelSession func() // cancels the main run, and with it every child
	// Yolo and Auto are called when /yolo, /auto or Shift+Tab change a mode.
	// The argument is the new value.
	Yolo         func(bool)
	Auto         func(bool)
	SetModel     func(name string) (model string, contextWindow int, err error)
	ListSessions func() ([]session.Listing, error)
	// OpenConfig reads the settings files for /config.
	OpenConfig func() (ConfigFiles, error)
	// ReloadSettings loads the saved settings and applies what can apply
	// now. It runs after a save from /config.
	ReloadSettings func() (Reloaded, error)
	// SystemPrompt returns the system prompt text shown by /systemprompt.
	SystemPrompt func() string
	// Background is called with the chosen policy and the queued messages.
	// An error is shown as a notice (for example on Windows), and the session
	// stays in the TUI.
	Background func(p BackgroundPolicy, queued []agent.UserInput) error
	// Park leaves the call of the open prompt parked. The TUI then quits and
	// the run ends at that call. nil means Ctrl+C denies it, as elsewhere.
	Park func()
	// Skills returns the text shown by /skills.
	Skills func() string
}
