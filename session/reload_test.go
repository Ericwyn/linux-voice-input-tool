package session

import (
	"testing"

	"linux-voice-input/config"
	"linux-voice-input/engine"
)

func TestReloadDeferredUntilAfterFinish(t *testing.T) {
	a := config.DefaultConfig()
	e, _ := engine.New(a)
	c := &Controller{engine: e, cfg: a, active: make(chan struct{})}
	b := *a
	b.Mode = config.Accurate
	if err := c.Reload(&b); err != nil || c.cfg != a {
		t.Fatal(err)
	}
	last := b
	last.Qwen.Hotwords = []string{"Redis"}
	if err := c.Reload(&last); err != nil {
		t.Fatal(err)
	}
	c.endSession()
	if c.cfg != &last || c.pending != nil || c.active != nil {
		t.Fatal("lost pending config")
	}
}
