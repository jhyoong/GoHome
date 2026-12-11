package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func newTestVision(detect func(context.Context, config.ModelConfig, string) bool) (*visionNotices, chan agent.Event) {
	got := make(chan agent.Event, 4)
	return &visionNotices{
		ctx:       context.Background(),
		sessionID: func() string { return "s1" },
		emit: func(id string, ev agent.Event) {
			if id == "s1" {
				got <- ev
			}
		},
		detect: detect,
	}, got
}

func TestVisionNotices_WarnsOncePerConfig(t *testing.T) {
	v, got := newTestVision(func(context.Context, config.ModelConfig, string) bool { return false })
	mc := config.ModelConfig{ModelName: "Qwen", APIKey: "k"}
	v.check("local", mc)
	select {
	case ev := <-got:
		want := "Vision support not detected for Qwen. Images may be ignored or rejected."
		if ev.Kind != agent.EventNotice || ev.Notice != want {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no notice")
	}
	v.check("local", mc)
	select {
	case ev := <-got:
		t.Fatalf("second notice: %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestVisionNotices_NoNoticeWhenDetected(t *testing.T) {
	v, got := newTestVision(func(context.Context, config.ModelConfig, string) bool { return true })
	v.check("local", config.ModelConfig{ModelName: "VL", APIKey: "k"})
	select {
	case ev := <-got:
		t.Fatalf("notice: %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestVisionNotices_DropsStaleResult(t *testing.T) {
	release := make(chan struct{})
	v, got := newTestVision(func(_ context.Context, mc config.ModelConfig, _ string) bool {
		if mc.ModelName == "Old" {
			<-release
		}
		return false
	})
	v.check("old", config.ModelConfig{ModelName: "Old", APIKey: "k"})
	v.check("new", config.ModelConfig{ModelName: "New", APIKey: "k"})
	ev := <-got
	if !strings.Contains(ev.Notice, "New") {
		t.Fatalf("event = %+v", ev)
	}
	close(release)
	select {
	case ev := <-got:
		t.Fatalf("stale notice: %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

// A config that already showed its notice is not checked again.
func TestVisionNotices_SkipsWarnedConfig(t *testing.T) {
	var calls atomic.Int32
	v, got := newTestVision(func(context.Context, config.ModelConfig, string) bool {
		calls.Add(1)
		return false
	})
	mc := config.ModelConfig{ModelName: "Qwen", APIKey: "k"}
	v.check("local", mc)
	<-got
	v.check("local", mc)
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 1 {
		t.Errorf("detect ran %d times, want 1", n)
	}
}

// A newer check stops the requests of an older one, whose result would be
// dropped anyway.
func TestVisionNotices_NewCheckCancelsOld(t *testing.T) {
	oldDone := make(chan error, 1)
	v, got := newTestVision(func(ctx context.Context, mc config.ModelConfig, _ string) bool {
		if mc.ModelName == "Old" {
			select {
			case <-ctx.Done():
				oldDone <- ctx.Err()
			case <-time.After(2 * time.Second):
				oldDone <- nil
			}
		}
		return false
	})
	v.check("old", config.ModelConfig{ModelName: "Old", APIKey: "k"})
	v.check("new", config.ModelConfig{ModelName: "New", APIKey: "k"})
	<-got
	if err := <-oldDone; err == nil {
		t.Error("the old check was not cancelled")
	}
}
