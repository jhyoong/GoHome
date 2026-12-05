package llm_test

import (
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/anthropic"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
)

func TestNew_Anthropic(t *testing.T) {
	c, err := llm.New(config.ModelConfig{Wire: config.WireAnthropic, BaseURL: "http://x"}, "key", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := c.(*anthropic.Client); !ok {
		t.Fatalf("want *anthropic.Client, got %T", c)
	}
}

func TestNew_OpenAI(t *testing.T) {
	c, err := llm.New(config.ModelConfig{Wire: config.WireOpenAI, BaseURL: "http://x"}, "key", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := c.(*openai.Client); !ok {
		t.Fatalf("want *openai.Client, got %T", c)
	}
}

func TestNew_UnknownWire(t *testing.T) {
	c, err := llm.New(config.ModelConfig{Wire: "bogus"}, "key", nil)
	if err == nil {
		t.Fatalf("want error for unknown wire, got client %v", c)
	}
	if c != nil {
		t.Fatalf("want nil client on error, got %T", c)
	}
}

func TestRetryPolicy_ModelOverridesGlobal(t *testing.T) {
	n, m := 5, -1
	global := &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &n, BaseMs: 2000}
	model := config.ModelConfig{Retry: &config.RetryConfig{MaxRetries: &m}}

	got := llm.RetryPolicy(global, model)
	want := common.RetryPolicy{Mode: config.RetryModeFixed, MaxRetries: -1, Base: 2 * time.Second, MaxDelay: config.DefaultRetryMaxDelayMs * time.Millisecond}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	def := llm.RetryPolicy(nil, config.ModelConfig{})
	if def.Mode != config.DefaultRetryMode || def.MaxRetries != config.DefaultRetryMaxRetries || def.Base != config.DefaultRetryBaseMs*time.Millisecond {
		t.Errorf("defaults: got %+v", def)
	}
}

func TestNew_ClientReportsPolicy(t *testing.T) {
	n := 0
	c, err := llm.New(config.ModelConfig{Wire: config.WireOpenAI, BaseURL: "http://x"}, "key", &config.RetryConfig{MaxRetries: &n})
	if err != nil {
		t.Fatal(err)
	}
	if got := common.RetryPolicyOf(c); got.MaxRetries != 0 {
		t.Errorf("MaxRetries = %d, want 0", got.MaxRetries)
	}
}
