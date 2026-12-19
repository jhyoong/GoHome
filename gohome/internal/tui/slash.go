package tui

import (
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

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
	OpenConfig   func() (config.AnnotatedSettings, error)
	// SystemPrompt returns the system prompt text shown by /systemprompt.
	SystemPrompt func() string
	// Skills returns the text shown by /skills.
	Skills func() string
}
