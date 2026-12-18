package settings

import (
	"reflect"
	"strings"
	"testing"

	"linux-voice-input/config"
)

func TestPanelRoundTrip(t *testing.T) {
	c := config.DefaultConfig()
	c.Notifications.Ignored = false
	c.Statistics.Enabled = true
	c.Dictionary = "/tmp/explicit.txt"
	p := newPanel(c, nil)
	if p.mode.Peek() != config.Fast {
		t.Fatal("default should be fast")
	}
	original, err := p.draft()
	if err != nil || !reflect.DeepEqual(c, original) {
		t.Fatal("lost unrelated settings", err)
	}
	p.mode.Set(config.Accurate)
	p.words.Set(" Redis\n redis，My Project,线程池")
	p.threads.Set("5")
	v, err := p.draft()
	if err != nil || v.Mode != config.Accurate || strings.Join(v.Qwen.Hotwords, ",") != "Redis,My Project,线程池" || v.SenseVoice.NumThreads != 5 {
		t.Fatal(err, v)
	}
	if c.Mode != config.Fast || len(c.Qwen.Hotwords) != 0 {
		t.Fatal("mutated loaded config")
	}
	p.reset(v)
	p.mode.Set(config.Fast)
	v, err = p.draft()
	if err != nil || len(v.Qwen.Hotwords) != 3 || len(v.Models()) != 1 {
		t.Fatal(err)
	}
	p.words.Set("")
	if d, e := p.draft(); e != nil || len(d.Qwen.Hotwords) != 0 {
		t.Fatal(e)
	}
	p.qthreads.Set("-5")
	if _, e := p.draft(); e == nil {
		t.Fatal("invalid threads accepted")
	}
	p.reset(c)
	p.words.Set(strings.Repeat("abc", 23))
	if _, e := p.draft(); e == nil {
		t.Fatal("invalid hotword accepted")
	}
}
