package tui

import (
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type ActiveModel struct {
	ConfigName, ModelName string
	ContextWindow         int
}

type Reloaded struct {
	Settings config.Settings
	Restart  []string
	Model    *ActiveModel
	Notice   string
	Changed  bool
}

type SlashCallbacks struct {
	NewSession     func() (string, error)
	ResumeSession  func(l session.Listing) (*session.Session, []*session.Session, error)
	CancelSession  func()
	Yolo           func(bool)
	Auto           func(bool)
	SetModel       func(name string) (model string, contextWindow int, err error)
	ListSessions   func() ([]session.Listing, error)
	OpenConfig     func() (ConfigFiles, error)
	ReloadSettings func() (Reloaded, error)
	SystemPrompt   func() string
	Background     func(p BackgroundPolicy, queued []agent.UserInput) error
	Park           func()
	Skills         func() string
}
