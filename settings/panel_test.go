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

func TestReplacementDraftAndPersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	cfg := config.DefaultConfig()
	p := newPanel(cfg, nil)
	if p.convertNumbers.Peek() {
		t.Fatal("number conversion should be opt-in")
	}
	p.convertNumbers.Set(true)
	p.replacements.Set("金牌模型，精排模型\n瑞迪斯,Redis")
	updated, err := p.draft()
	if err != nil || !cfg.Replacements.IsZero() || cfg.ConvertChineseNumbers {
		t.Fatal("mutated initial settings", err)
	}
	if err = config.Save(updated); err != nil {
		t.Fatal(err)
	}
	p.reload()
	if !p.convertNumbers.Peek() || !p.base.ConvertChineseNumbers || !p.itn.Peek() {
		t.Fatal("number conversion and SenseVoice ITN are independent")
	}
	if p.replacements.Peek() != "金牌模型,精排模型\n瑞迪斯,Redis" || p.base.Replacements.Apply("金牌模型") != "精排模型" {
		t.Fatal("lost rules", p.status.Peek(), p.replacements.Peek())
	}
	p.replacements.Set("invalid")
	if _, err = p.draft(); err == nil {
		t.Fatal("accepted malformed rule")
	}
	p.replacements.Set("")
	p.convertNumbers.Set(false)
	updated, err = p.draft()
	if err != nil {
		t.Fatal(err)
	}
	if err = config.Save(updated); err != nil {
		t.Fatal(err)
	}
	p.reload()
	if !p.base.Replacements.IsZero() || p.convertNumbers.Peek() || p.base.ConvertChineseNumbers {
		t.Fatal("failed to clear rules")
	}
}
