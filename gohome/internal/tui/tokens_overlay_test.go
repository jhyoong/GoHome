package tui

import (
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestTokensOverlay_OtherKeysIgnored(t *testing.T) {
	closed := false
	sv := &SessionView{ID: "main"}
	overlay := NewTokensOverlay(sv, "test", 10000, func() { closed = true })
	overlay.HandleInput(tuitest.Text("x"))
	if closed {
		t.Fatal("expected non-Esc key to not trigger close")
	}
}
